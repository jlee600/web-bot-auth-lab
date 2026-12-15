package main

import (
	"crypto/ed25519"
	"fmt"
	"github.com/jlee600/web-bot-auth-lab/internal/lab"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"sort"
	"sync"
	"time"
)

const rate = 150
const samples = 300

type observation struct {
	elapsed time.Duration
	ok      bool
}

func (s *session) measure(name string, round int, targets []string, verified bool, rotate bool) error {
	first := s.site.Key("first")
	var next ed25519.PrivateKey
	startQueries := s.site.Queries.Load()
	obs := make([]observation, samples)
	var wg sync.WaitGroup
	start := time.Now()
	for i := range obs {
		time.Sleep(time.Until(start.Add(time.Duration(i) * time.Second / rate)))
		if rotate && i == 30 {
			s.site.Add("second")
			next = s.site.Key("second")
		}
		id, key := "first", first
		if rotate && i >= 225 {
			id, key = "second", next
		}
		wg.Add(1)
		go func(i int, id string, key ed25519.PrivateKey) {
			defer wg.Done()
			t := time.Now()
			status, body, _, e := lab.Request(targets[i%len(targets)], id, key)
			expected := "anonymous"
			if verified {
				expected = lab.Agent
			}
			obs[i] = observation{time.Since(t), e == nil && status == 200 && body == expected}
		}(i, id, key)
	}
	wg.Wait()
	duration := time.Since(start)
	failed := 0
	for _, o := range obs {
		if !o.ok {
			failed++
		}
	}
	sort.Slice(obs, func(i, j int) bool { return obs[i].elapsed < obs[j].elapsed })
	fmt.Printf("%s,%d,%d,%d,%.1f,%.3f,%d,%d\n", name, round, rate, samples, float64(samples)/duration.Seconds(), float64(obs[(99*samples+99)/100-1].elapsed.Microseconds())/1000, s.site.Queries.Load()-startQueries, failed)
	if failed > 0 {
		return fmt.Errorf("%d requests had unexpected outcomes", failed)
	}
	return nil
}
func (s *session) bench() error {
	u, _ := url.Parse(s.site.Origin.URL)
	p := httptest.NewServer(httputil.NewSingleHostReverseProxy(u))
	defer p.Close()
	fmt.Println("mode,round,offered_rps,requests,achieved_rps,p99_ms,key_fetches,unexpected")
	for round := 1; round <= 3; round++ {
		modes := []string{"proxy", "uncached", "cached"}
		for j := range modes {
			mode := modes[(round-1+j)%len(modes)]
			urls := []string{p.URL}
			if mode != "proxy" {
				ttl := 60
				if mode == "uncached" {
					ttl = 0
				}
				group := fmt.Sprintf("%s-%d", mode, round)
				a, b := s.start(group, ttl, 10000, false), s.start(group, ttl, 10000, false)
				urls = []string{a.URL, b.URL}
			}
			if e := s.measure(mode, round, urls, mode != "proxy", false); e != nil {
				return e
			}
		}
	}
	a, b := s.start("rotation-load", 1, 10000, false), s.start("rotation-load", 1, 10000, false)
	return s.measure("rotation", 1, []string{a.URL, b.URL}, true, true)
}
