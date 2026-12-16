package main

import (
	"crypto/ed25519"
	"fmt"
	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
	"sort"
	"sync"
	"time"
)

const rotationRate = 150

type observation struct {
	elapsed time.Duration
	ok      bool
}

func (s *session) measure(name string, round, rate int, targets []string, verified bool, rotate bool) error {
	first := s.site.Key("first")
	var next ed25519.PrivateKey
	startQueries := s.site.Queries.Load()
	samples := rate * 2
	obs := make([]observation, samples)
	var wg sync.WaitGroup
	start := time.Now()
	for i := range obs {
		time.Sleep(time.Until(start.Add(time.Duration(i) * time.Second / time.Duration(rate))))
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
func (s *session) measurePair(exe, mode string, rate, round int) error {
	var replicas []*lab.Replica
	defer func() {
		for _, replica := range replicas {
			replica.Close()
		}
	}()
	for i := 0; i < 2; i++ {
		var replica *lab.Replica
		var err error
		if mode == "proxy" {
			replica, err = s.site.StartBaseline(exe)
		} else {
			ttl := 60
			if mode == "uncached" {
				ttl = 0
			}
			group := fmt.Sprintf("%s:%s-%d-%d", s.ns, mode, rate, round)
			replica, err = s.site.Start(s.binary, s.redis, group, ttl, 10000, false)
		}
		if err != nil {
			return err
		}
		replicas = append(replicas, replica)
	}
	return s.measure(mode, round, rate, []string{replicas[0].URL, replicas[1].URL}, mode != "proxy", false)
}

func (s *session) bench(exe string, rates []int, rounds int) error {
	fmt.Println("mode,round,offered_rps,requests,achieved_rps,p99_ms,key_fetches,unexpected")
	modes := []string{"proxy", "uncached", "cached"}
	for _, rate := range rates {
		for round := 1; round <= rounds; round++ {
			for i := range modes {
				mode := modes[(round-1+i)%len(modes)]
				if err := s.measurePair(exe, mode, rate, round); err != nil {
					return fmt.Errorf("%s at %d requests/sec, round %d: %w", mode, rate, round, err)
				}
			}
		}
	}
	a, b := s.start("rotation-load", 1, 10000, false), s.start("rotation-load", 1, 10000, false)
	return s.measure("rotation", 1, rotationRate, []string{a.URL, b.URL}, true, true)
}
