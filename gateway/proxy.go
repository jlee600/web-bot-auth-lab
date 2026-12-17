package gateway

import (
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
type Policy struct {
	Bots          map[string]Bot
	Anonymous     int
	Allow         Allow
	Remember      Remember
	Shadow        bool
	QuotaFailOpen bool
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
			http.Error(w, "only bodyless GET requests are supported", 405)
			return
		}
		r.Header.Del("X-Verified-Bot")
		id, limit := "anonymous", p.Anonymous
		if bot, ok := p.Bots[r.Header.Get("Signature-Agent")]; ok {
			proof, verified := verify(r, bot.Agent, bot.Lookup, time.Now())
			if verified {
				if p.Remember != nil {
					if proof.nonce == "" {
						http.Error(w, "a signed nonce is required", http.StatusUnauthorized)
						return
					}
					fresh, err := p.Remember(r.Context(), bot.Agent, proof.nonce, proof.expires)
					if err != nil {
						http.Error(w, "replay store unavailable", http.StatusServiceUnavailable)
						return
					}
					if !fresh {
						http.Error(w, "nonce already used", http.StatusConflict)
						return
					}
				}
				id, limit = bot.Agent, bot.Limit
				r.Header.Set("X-Verified-Bot", id)
			}
		}
		allowed, e := p.Allow(r.Context(), id, limit)
		if e != nil {
			if !p.QuotaFailOpen {
				http.Error(w, "quota store unavailable", http.StatusServiceUnavailable)
				return
			}
			r.Header.Del("X-Verified-Bot")
			w.Header().Set("X-Bot-Decision", "quota-unavailable")
			proxy.ServeHTTP(w, r)
			return
		}
		if !allowed {
			if !p.Shadow {
				http.Error(w, "rate limit exceeded", 429)
				return
			}
			slog.Info("request over shadow quota", "identity", id, "limit", limit)
			w.Header().Set("X-Bot-Decision", "would-limit")
		}
		proxy.ServeHTTP(w, r)
	})
}
