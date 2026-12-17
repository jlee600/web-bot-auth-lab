package main

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/felixge/httpsnoop"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type telemetry struct {
	registry  *prometheus.Registry
	requests  *prometheus.CounterVec
	decisions *prometheus.CounterVec
	directory *prometheus.CounterVec
	duration  prometheus.Histogram
	provider  *sdktrace.TracerProvider
}

func newTelemetry(cfg config) (*telemetry, error) {
	t := &telemetry{}
	if cfg.AdminListen != "" {
		t.registry = prometheus.NewRegistry()
		t.requests = prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gateway_http_requests_total", Help: "Completed data-plane requests by HTTP status code.",
		}, []string{"status"})
		t.decisions = prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gateway_decisions_total", Help: "Gateway policy decisions by outcome.",
		}, []string{"decision"})
		t.directory = prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gateway_directory_events_total", Help: "Directory cache lookups and refresh events.",
		}, []string{"event"})
		t.duration = prometheus.NewHistogram(prometheus.HistogramOpts{
			Name: "gateway_http_request_duration_seconds", Help: "Data-plane response time in seconds.",
			Buckets: []float64{.0001, .00025, .0005, .001, .0025, .005, .01, .02, .05, .1, .25, .5, 1, 2, 5, 10},
		})
		t.registry.MustRegister(t.requests, t.decisions, t.directory, t.duration,
			collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	}
	if cfg.TraceEndpoint != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		exporter, err := otlptracehttp.New(ctx, otlptracehttp.WithEndpointURL(cfg.TraceEndpoint))
		if err != nil {
			return nil, err
		}
		sampleRate := .1
		if cfg.TraceSampleRate != nil {
			sampleRate = *cfg.TraceSampleRate
		}
		t.provider = sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(exporter),
			sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(sampleRate))),
			sdktrace.WithResource(resource.NewSchemaless(attribute.String("service.name", "web-bot-auth-gateway"))),
		)
	}
	return t, nil
}

func (t *telemetry) close() {
	if t.provider != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = t.provider.Shutdown(ctx)
	}
}

func (t *telemetry) observeDecision(decision string) {
	t.decisions.WithLabelValues(decision).Inc()
}

func (t *telemetry) observeDirectory(event string) {
	t.directory.WithLabelValues(event).Inc()
}

func (t *telemetry) stage(ctx context.Context, name string) (context.Context, func()) {
	ctx, span := t.provider.Tracer("gateway").Start(ctx, name)
	return ctx, func() { span.End() }
}

func (t *telemetry) observeRequests(next http.Handler) http.Handler {
	if t.registry == nil && t.provider == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var span trace.Span
		if t.provider != nil {
			ctx, traced := t.provider.Tracer("gateway").Start(r.Context(), "gateway.request", trace.WithSpanKind(trace.SpanKindServer))
			span = traced
			defer span.End()
			r = r.WithContext(ctx)
		}
		result := httpsnoop.CaptureMetrics(next, w, r)
		if t.registry != nil {
			t.requests.WithLabelValues(strconv.Itoa(result.Code)).Inc()
			t.duration.Observe(result.Duration.Seconds())
		}
		if span != nil {
			span.SetAttributes(attribute.Int("http.response.status_code", result.Code))
			if result.Code >= 500 {
				span.SetStatus(codes.Error, "gateway request failed")
			}
		}
	})
}

func (t *telemetry) adminHandler(store *redis.Client, requireRedis bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(t.registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if requireRedis {
			ctx, cancel := context.WithTimeout(r.Context(), 300*time.Millisecond)
			defer cancel()
			if store.Ping(ctx).Err() != nil {
				http.Error(w, "quota store unavailable", http.StatusServiceUnavailable)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
	return mux
}
