package main

import (
	"crypto/ed25519"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
)

const (
	rotationRate = 150
	maxInFlight  = 1024
	maxSamples   = 1_000_000
)

type benchOptions struct {
	duration   time.Duration
	warmup     time.Duration
	modes      []string
	rotation   bool
	profileDir string
}

type observation struct {
	dispatch, elapsed time.Duration
	completed         time.Time
	ok                bool
}

type loadResult struct {
	samples    []observation
	dropped    int
	unexpected int
	onTime     int
}

func runLoad(rate, count int, targets []string, expected string, signer func(int) (string, ed25519.PrivateKey)) loadResult {
	slots := make(chan struct{}, maxInFlight)
	observations := make([]observation, count)
	var workers sync.WaitGroup
	start := time.Now()
	end := start.Add(time.Duration(count) * time.Second / time.Duration(rate))
	for i := range observations {
		scheduled := start.Add(time.Duration(i) * time.Second / time.Duration(rate))
		time.Sleep(time.Until(scheduled))
		if !time.Now().Before(end) {
			break
		}
		select {
		case slots <- struct{}{}:
		default:
			continue
		}
		id, key := signer(i)
		workers.Add(1)
		go func() {
			defer workers.Done()
			defer func() { <-slots }()
			dispatch := time.Since(scheduled)
			if !time.Now().Before(end) {
				return
			}
			status, body, _, err := lab.Request(targets[i%len(targets)], id, key)
			completed := time.Now()
			observations[i] = observation{dispatch, completed.Sub(scheduled), completed, err == nil && status == 200 && body == expected}
		}()
	}
	workers.Wait()

	result := loadResult{samples: observations[:0]}
	for _, sample := range observations {
		switch {
		case sample.completed.IsZero():
			result.dropped++
			continue
		case !sample.ok:
			result.unexpected++
		case sample.completed.Before(end):
			result.onTime++
		}
		result.samples = append(result.samples, sample)
	}
	return result
}

func percentile(values []time.Duration, percent int) string {
	if len(values) == 0 {
		return ""
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return fmt.Sprintf("%.3f", float64(values[(percent*len(values)+99)/100-1])/float64(time.Millisecond))
}

var benchColumns = []string{
	"mode", "round", "offered_rps", "requests", "achieved_rps", "p99_ms", "key_fetches", "unexpected",
	"duration_seconds", "dispatched", "dropped", "completed_in_window", "p50_ms", "p95_ms", "dispatch_p99_ms",
	"proxy_cpu_seconds", "proxy_peak_rss_kib",
}

func (result loadResult) record(mode string, round, rate int, duration time.Duration, fetches int64, cpu, rss string) []string {
	latency := make([]time.Duration, 0, len(result.samples))
	dispatch := make([]time.Duration, 0, len(result.samples))
	for _, sample := range result.samples {
		dispatch = append(dispatch, sample.dispatch)
		if sample.ok {
			latency = append(latency, sample.elapsed)
		}
	}
	return []string{
		mode, strconv.Itoa(round), strconv.Itoa(rate), strconv.Itoa(len(result.samples) + result.dropped),
		fmt.Sprintf("%.1f", float64(result.onTime)/duration.Seconds()), percentile(latency, 99),
		strconv.FormatInt(fetches, 10), strconv.Itoa(result.unexpected), strconv.FormatFloat(duration.Seconds(), 'f', -1, 64),
		strconv.Itoa(len(result.samples)), strconv.Itoa(result.dropped), strconv.Itoa(result.onTime),
		percentile(latency, 50), percentile(latency, 95), percentile(dispatch, 99), cpu, rss,
	}
}

func (s *session) measureMode(out *csv.Writer, exe, mode string, rate, round int, options benchOptions) error {
	var replicas []*lab.Replica
	var targets []string
	defer func() {
		for _, replica := range replicas {
			replica.Close()
		}
	}()
	if mode == "direct" {
		targets = []string{s.site.Origin.URL}
	} else {
		for i := range 2 {
			var replica *lab.Replica
			var err error
			if mode == "proxy" {
				replica, err = s.site.StartBaseline(exe)
			} else {
				ttl := int((options.warmup+options.duration)/time.Second) + 10
				if mode == "uncached" {
					ttl = 0
				}
				quota := rate * int((options.warmup+options.duration)/time.Second)
				namespace := fmt.Sprintf("%s:%s-%d-%d", s.ns, mode, rate, round)
				settings := lab.GatewayOptions{
					CacheSeconds: ttl, WindowSeconds: 60, BotLimit: quota, AnonymousLimit: quota,
				}
				if options.profileDir != "" {
					settings.Profile = filepath.Join(options.profileDir, fmt.Sprintf("%s-%d-%d-replica-%d.pprof", mode, rate, round, i+1))
				}
				replica, err = s.site.StartGateway(s.binary, s.redis, namespace, settings)
			}
			if err != nil {
				return err
			}
			replicas = append(replicas, replica)
			targets = append(targets, replica.URL)
		}
	}

	lab.Client.CloseIdleConnections()
	expected := "anonymous"
	if mode == "uncached" || mode == "cached" {
		expected = lab.Agent
	}
	key := s.site.Key("first")
	signer := func(int) (string, ed25519.PrivateKey) { return "first", key }
	if options.warmup > 0 {
		runLoad(rate, rate*int(options.warmup/time.Second), targets, expected, signer)
	}
	startQueries := s.site.Queries.Load()
	count := rate * int(options.duration/time.Second)
	stopSampling := lab.SampleRSS(replicas)
	result := runLoad(rate, count, targets, expected, signer)
	rss := stopSampling()
	fetches := s.site.Queries.Load() - startQueries
	var cpu string
	if len(replicas) > 0 {
		var used time.Duration
		for _, replica := range replicas {
			used += replica.Close()
		}
		cpu = fmt.Sprintf("%.3f", used.Seconds())
		replicas = nil
	}
	return out.Write(result.record(mode, round, rate, options.duration, fetches, cpu, rss))
}

func (s *session) bench(exe string, rates []int, rounds int, options benchOptions) error {
	out := csv.NewWriter(os.Stdout)
	if err := out.Write(benchColumns); err != nil {
		return err
	}
	for _, rate := range rates {
		for round := 1; round <= rounds; round++ {
			for i := range options.modes {
				mode := options.modes[(round-1+i)%len(options.modes)]
				if err := s.measureMode(out, exe, mode, rate, round, options); err != nil {
					return fmt.Errorf("%s at %d requests/sec, round %d: %w", mode, rate, round, err)
				}
				out.Flush()
				if err := out.Error(); err != nil {
					return err
				}
			}
		}
	}
	if !options.rotation {
		return nil
	}
	a, b := s.start("rotation-load", 1, 10000, false), s.start("rotation-load", 1, 10000, false)
	first := s.site.Key("first")
	var replacement ed25519.PrivateKey
	before := s.site.Queries.Load()
	result := runLoad(rotationRate, 300, []string{a.URL, b.URL}, lab.Agent, func(index int) (string, ed25519.PrivateKey) {
		if index < 30 {
			return "first", first
		}
		if replacement == nil {
			s.site.Add("second")
			replacement = s.site.Key("second")
		}
		if index >= 225 {
			return "second", replacement
		}
		return "first", first
	})
	if err := out.Write(result.record("rotation", 1, rotationRate, 2*time.Second, s.site.Queries.Load()-before, "", "")); err != nil {
		return err
	}
	out.Flush()
	if result.unexpected+result.dropped != 0 {
		return fmt.Errorf("rotation saw %d unexpected outcomes and %d dropped requests", result.unexpected, result.dropped)
	}
	return out.Error()
}
