package gateway

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"
)

type Bot struct {
	Agent  string
	Lookup Lookup
	Limit  int
}
type StartStage func(context.Context, string) (context.Context, func())

func (start StartStage) begin(ctx context.Context, name string) (context.Context, func()) {
	if start == nil {
		return ctx, func() {}
	}
	return start(ctx, name)
}

type Policy struct {
	Bots            map[string]Bot
	Anonymous       int
	Allow           Allow
	Remember        Remember
	Shadow          bool
	QuotaFailOpen   bool
	ObserveDecision func(string)
	TraceStage      StartStage
}

func (p Policy) decision(outcome string) {
	if p.ObserveDecision != nil {
		p.ObserveDecision(outcome)
	}
}

func (p Policy) Handler(upstream *url.URL) http.Handler {
	proxy := &httputil.ReverseProxy{Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(upstream)
		for _, h := range []string{"Signature", "Signature-Agent", "Signature-Input", "X-Verified-Bot", "X-Bot-Decision"} {
			pr.Out.Header.Del(h)
		}
		if id := pr.In.Header.Get("X-Verified-Bot"); id != "" {
			pr.Out.Header.Set("X-Verified-Bot", id)
		}
	}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
			p.decision("unsupported")
			http.Error(w, "only bodyless GET requests are supported", 405)
			return
		}
		r.Header.Del("X-Verified-Bot")
		id, limit := "anonymous", p.Anonymous
		if bot, ok := p.Bots[r.Header.Get("Signature-Agent")]; ok {
			ctx, end := p.TraceStage.begin(r.Context(), "signature.verify")
			signed := r
			if p.TraceStage != nil {
				signed = r.WithContext(ctx)
			}
			proof, verified := verify(signed, bot.Agent, bot.Lookup, time.Now())
			end()
			if verified {
				if p.Remember != nil {
					if proof.nonce == "" {
						p.decision("nonce_missing")
						http.Error(w, "a signed nonce is required", http.StatusUnauthorized)
						return
					}
					ctx, end := p.TraceStage.begin(r.Context(), "nonce.reserve")
					fresh, err := p.Remember(ctx, bot.Agent, proof.nonce, proof.expires)
					end()
					if err != nil {
						p.decision("nonce_store_unavailable")
						http.Error(w, "replay store unavailable", http.StatusServiceUnavailable)
						return
					}
					if !fresh {
						p.decision("replay_rejected")
						http.Error(w, "nonce already used", http.StatusConflict)
						return
					}
				}
				id, limit = bot.Agent, bot.Limit
				r.Header.Set("X-Verified-Bot", id)
			}
		}
		ctx, end := p.TraceStage.begin(r.Context(), "quota.check")
		allowed, e := p.Allow(ctx, id, limit)
		end()
		outcome := "anonymous"
		if id != "anonymous" {
			outcome = "verified"
		}
		if e != nil {
			if !p.QuotaFailOpen {
				p.decision("quota_store_unavailable")
				http.Error(w, "quota store unavailable", http.StatusServiceUnavailable)
				return
			}
			r.Header.Del("X-Verified-Bot")
			w.Header().Set("X-Bot-Decision", "quota-unavailable")
			p.decision("quota_anonymous_fallback")
			p.forward(proxy, w, r)
			return
		}
		if !allowed {
			if !p.Shadow {
				p.decision("rate_limited")
				http.Error(w, "rate limit exceeded", 429)
				return
			}
			slog.Info("request over shadow quota", "identity", id, "limit", limit)
			w.Header().Set("X-Bot-Decision", "would-limit")
			outcome = "shadow_limited"
		}
		p.decision(outcome)
		p.forward(proxy, w, r)
	})
}

func (p Policy) forward(proxy *httputil.ReverseProxy, w http.ResponseWriter, r *http.Request) {
	if p.TraceStage == nil {
		proxy.ServeHTTP(w, r)
		return
	}
	ctx, end := p.TraceStage.begin(r.Context(), "origin.forward")
	defer end()
	proxy.ServeHTTP(w, r.WithContext(ctx))
}
