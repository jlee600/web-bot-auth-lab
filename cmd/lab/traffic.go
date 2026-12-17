package main

import (
	"crypto/ed25519"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

func serveLabOrigin(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /catalog", func(w http.ResponseWriter, r *http.Request) {
		name := r.Header.Get("X-Verified-Bot")
		if name == "" {
			name = "anonymous"
		}
		_, _ = fmt.Fprint(w, name)
	})
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 2 * time.Second}
	return server.ListenAndServe()
}

func deploymentTraffic(target string, rate, duration int) error {
	endpoint, err := url.Parse(target)
	if err != nil || endpoint.Scheme != "http" || endpoint.User != nil || endpoint.RawQuery != "" ||
		endpoint.Fragment != "" || endpoint.Path != "" {
		return fmt.Errorf("traffic requires a local HTTP endpoint without a path")
	}
	host := endpoint.Hostname()
	if host != "gateway" && host != "localhost" && !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("traffic is limited to loopback and the gateway service in the lab namespace")
	}
	if rate < 1 || duration < 1 || duration > 240 || rate > 10000 || rate*duration > maxSamples {
		return fmt.Errorf("invalid traffic rate or duration")
	}
	result := runLoad(rate, rate*duration, []string{target}, "anonymous",
		func(int) (string, ed25519.PrivateKey) { return "", nil })
	fmt.Println("offered_rps,duration_seconds,requests,completed_in_window,dropped,unexpected,p99_ms")
	row := result.record("traffic", 1, rate, time.Duration(duration)*time.Second, 0, "", "")
	fmt.Printf("%s,%s,%s,%s,%s,%s,%s\n", row[2], row[8], row[3], row[11], row[10], row[7], row[5])
	if len(result.samples) == 0 {
		return fmt.Errorf("no requests dispatched")
	}
	return nil
}
