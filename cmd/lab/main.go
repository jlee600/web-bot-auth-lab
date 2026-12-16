package main

import (
	"flag"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"

	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
	"log"
	"os"
	"path/filepath"
	"time"
)

type session struct {
	site              *lab.Site
	binary, redis, ns string
	replicas          []*lab.Replica
}

func (s *session) start(group string, ttl, quota int, shadow bool) *lab.Replica {
	r, e := s.site.Start(s.binary, s.redis, s.ns+":"+group, ttl, quota, shadow)
	if e != nil {
		panic(e)
	}
	s.replicas = append(s.replicas, r)
	return r
}
func execute() error {
	redis := flag.String("redis", "127.0.0.1:6379", "Redis address")
	mode := flag.String("mode", "demo", "demo or bench")
	rates := flag.String("rates", "150", "comma-separated offered requests per second")
	rounds := flag.Int("rounds", 3, "benchmark rounds per rate")
	listen := flag.String("listen", "", "baseline listener")
	upstream := flag.String("upstream", "", "baseline upstream")
	flag.Parse()

	if *mode == "baseline" {
		target, err := url.Parse(*upstream)
		if err != nil || target.Host == "" || *listen == "" {
			return fmt.Errorf("baseline needs a listener and upstream")
		}
		server := &http.Server{
			Addr: *listen, Handler: httputil.NewSingleHostReverseProxy(target),
			ReadHeaderTimeout: 3 * time.Second,
		}
		return server.ListenAndServe()
	}
	root, e := os.MkdirTemp("", "bot-lab-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(root)
	site, e := lab.NewSite(root)
	if e != nil {
		return e
	}
	defer site.Close()
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	s := session{site: site, binary: filepath.Join(filepath.Dir(exe), "gateway"), redis: *redis, ns: fmt.Sprintf("lab-%d", time.Now().UnixNano())}
	defer func() {
		for _, r := range s.replicas {
			r.Close()
		}
	}()
	switch *mode {
	case "demo":
		return s.demo()
	case "bench":
		var offered []int
		for _, value := range strings.Split(*rates, ",") {
			rate, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || rate < 1 || rate > 1000 {
				return fmt.Errorf("invalid offered rate %q (expected 1 to 1000)", value)
			}
			offered = append(offered, rate)
		}
		if *rounds < 1 || *rounds > 20 {
			return fmt.Errorf("rounds must be between 1 and 20")
		}
		return s.bench(exe, offered, *rounds)
	default:
		return fmt.Errorf("unknown mode %q", *mode)
	}
}
func main() {
	if e := execute(); e != nil {
		log.Fatal(e)
	}
}
