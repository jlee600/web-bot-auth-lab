package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/jlee600/web-bot-auth-lab/gateway"
	"github.com/redis/go-redis/v9"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type registration struct {
	Agent, Directory string
	Limit            int
}
type config struct {
	Listen, Upstream, Redis, CA, Namespace string
	WindowSeconds, CacheSeconds, Anonymous int
	Shadow                                 bool
	Bots                                   []registration
}

func main() {
	file := flag.String("config", "gateway.json", "path to the gateway configuration")
	flag.Parse()
	b, e := os.ReadFile(*file)
	if e != nil {
		log.Fatal(e)
	}
	var c config
	if e = json.Unmarshal(b, &c); e != nil {
		log.Fatal(e)
	}
	if c.Listen == "" || c.Redis == "" || c.Namespace == "" || c.WindowSeconds < 1 || c.CacheSeconds < 0 || c.Anonymous < 1 {
		log.Fatal("invalid gateway configuration")
	}
	upstream, e := url.Parse(c.Upstream)
	if e != nil || upstream.Host == "" || (upstream.Scheme != "http" && upstream.Scheme != "https") {
		log.Fatal("invalid upstream")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if c.CA != "" {
		pem, e := os.ReadFile(c.CA)
		if e != nil {
			log.Fatal(e)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			log.Fatal("invalid directory CA")
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	client := &http.Client{Timeout: 2 * time.Second, Transport: transport}
	store := redis.NewClient(&redis.Options{Addr: c.Redis, DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second, MaxRetries: -1})
	defer store.Close()
	namespace := c.Namespace
	if c.Shadow {
		namespace += ":shadow"
	} else {
		namespace += ":enforce"
	}
	p := gateway.Policy{Allow: gateway.RedisQuota(store, namespace, time.Duration(c.WindowSeconds)*time.Second), Anonymous: c.Anonymous, Shadow: c.Shadow, Bots: map[string]gateway.Bot{}}
	for _, bot := range c.Bots {
		a, e := url.Parse(bot.Agent)
		if e != nil || a.Scheme != "https" || a.Host == "" || strings.ContainsAny(bot.Agent, "\\\"") || bot.Limit < 1 {
			log.Fatal("invalid bot registration")
		}
		d, e := url.Parse(bot.Directory)
		if e != nil || d.Scheme != "https" || d.Host == "" {
			log.Fatal("invalid directory")
		}
		key := fmt.Sprintf("sig1=%q", bot.Agent)
		if _, exists := p.Bots[key]; exists {
			log.Fatal("duplicate bot")
		}
		directory := &gateway.Directory{URL: bot.Directory, Client: client, TTL: time.Duration(c.CacheSeconds) * time.Second}
		p.Bots[key] = gateway.Bot{Agent: bot.Agent, Lookup: directory.Lookup, Limit: bot.Limit}
	}
	server := &http.Server{Addr: c.Listen, Handler: p.Handler(upstream), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	log.Printf("listening on %s", c.Listen)
	log.Fatal(server.ListenAndServe())
}
