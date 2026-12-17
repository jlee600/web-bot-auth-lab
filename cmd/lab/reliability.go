package main

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
	"github.com/redis/go-redis/v9"
)

func (s *session) reliability() error {
	fmt.Println("experiment,phase,requests,verified,anonymous,unavailable,key_fetches,elapsed_ms")
	if err := s.checkDirectory(); err != nil {
		return err
	}
	return s.checkRedisOutage()
}

func (s *session) checkDirectory() error {
	var replicas []*lab.Replica
	started := time.Now()
	s.site.DelayMS.Store(60)
	defer s.site.DelayMS.Store(0)
	defer s.site.Down.Store(false)
	for range 2 {
		replica, err := s.site.StartGateway(s.binary, s.redis, s.ns+":directory", lab.GatewayOptions{
			CacheSeconds: 1, StaleCacheSeconds: 2, WindowSeconds: 60, BotLimit: 1000, AnonymousLimit: 1000,
		})
		if err != nil {
			return err
		}
		s.replicas = append(s.replicas, replica)
		replicas = append(replicas, replica)
	}

	key := s.site.Key("first")
	before := s.site.Queries.Load()
	const clients = 48
	var verified atomic.Int32
	var workers sync.WaitGroup
	launch := make(chan struct{})
	started = time.Now()
	for i := range clients {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-launch
			status, identity, _, err := lab.Request(replicas[i%2].URL, "first", key)
			if err == nil && status == http.StatusOK && identity == lab.Agent {
				verified.Add(1)
			}
		}()
	}
	close(launch)
	workers.Wait()

	fetches := s.site.Queries.Load() - before
	fmt.Printf("directory,cold-burst,%d,%d,0,0,%d,%d\n", clients, verified.Load(), fetches, time.Since(started).Milliseconds())
	if verified.Load() != clients || fetches != 2 {
		return fmt.Errorf("expected %d verified requests and two fetches on cold caches", clients)
	}
	before = s.site.Queries.Load()
	started = time.Now()
	for i := range 16 {
		status, identity, _, err := lab.Request(replicas[i%2].URL, "not-listed", key)
		if err != nil || status != http.StatusOK || identity != "anonymous" {
			return fmt.Errorf("missing key did not get anonymous treatment")
		}
	}
	fetches = s.site.Queries.Load() - before
	fmt.Printf("directory,key-absent,16,0,16,0,%d,%d\n", fetches, time.Since(started).Milliseconds())
	if fetches != 0 {
		return fmt.Errorf("missing keys triggered extra fetches while the snapshot was fresh")
	}

	time.Sleep(1100 * time.Millisecond)
	s.site.Down.Store(true)
	started = time.Now()
	status, identity, _, err := lab.Request(replicas[0].URL, "first", key)
	if err != nil || status != http.StatusOK || identity != lab.Agent {
		return fmt.Errorf("expected verified identity within configured stale allowance, got %d %q %v", status, identity, err)
	}
	fmt.Printf("directory,short-outage,1,1,0,0,,%d\n", time.Since(started).Milliseconds())

	time.Sleep(2100 * time.Millisecond)
	started = time.Now()
	status, identity, _, err = lab.Request(replicas[0].URL, "first", key)
	if err != nil || status != http.StatusOK || identity != "anonymous" {
		return fmt.Errorf("stale key still verified after grace expired: %d %q %v", status, identity, err)
	}
	fmt.Printf("directory,stale-expired,1,0,1,0,,%d\n", time.Since(started).Milliseconds())

	s.site.Add("second")
	s.site.Remove("first")
	s.site.Down.Store(false)
	started = time.Now()
	for {
		status, identity, _, err = lab.Request(replicas[0].URL, "second", s.site.Key("second"))
		if err == nil && status == http.StatusOK && identity == lab.Agent {
			break
		}
		if time.Since(started) > 2500*time.Millisecond {
			return fmt.Errorf("directory did not recover on time")
		}
		time.Sleep(25 * time.Millisecond)
	}
	status, identity, _, err = lab.Request(replicas[0].URL, "first", key)
	if err != nil || status != http.StatusOK || identity != "anonymous" {
		return fmt.Errorf("retired key remained verified after a successful refresh")
	}
	fmt.Printf("directory,recovered-and-rotated,2,1,1,0,,%d\n", time.Since(started).Milliseconds())
	return nil
}

func (s *session) checkRedisOutage() error {
	type outcome struct {
		status   int
		body     string
		decision string
		err      error
	}
	var replicas []*lab.Replica
	key := s.site.Key("second")
	for i, policy := range []string{"closed", "anonymous", "anonymous"} {
		replica, err := s.site.StartGateway(s.binary, s.redis, fmt.Sprintf("%s:outage-%d", s.ns, i), lab.GatewayOptions{
			QuotaOnError: policy, ReplayProtection: i == 2, CacheSeconds: 60, WindowSeconds: 60, BotLimit: 100, AnonymousLimit: 100,
		})
		if err != nil {
			return err
		}
		s.replicas = append(s.replicas, replica)
		replicas = append(replicas, replica)
		nonce := ""
		if i == 2 {
			nonce = "warmup-outage-nonce"
		}
		status, body, _, err := lab.SignedRequest(replica.URL, "second", key, time.Now(), nonce)
		if err != nil || status != http.StatusOK || body != lab.Agent {
			return fmt.Errorf("outage warmup failed: %d %q %v", status, body, err)
		}
	}
	store := redis.NewClient(&redis.Options{Addr: s.redis})
	defer store.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.Do(ctx, "CLIENT", "PAUSE", 1800, "ALL").Err(); err != nil {
		return err
	}
	start := time.Now()
	outcomes := make([]outcome, len(replicas))
	var workers sync.WaitGroup
	for i, replica := range replicas {
		workers.Add(1)
		go func() {
			defer workers.Done()
			nonce := ""
			if i == 2 {
				nonce = "paused-outage-nonce"
			}
			code, body, decision, err := lab.SignedRequest(replica.URL, "second", key, time.Now(), nonce)
			outcomes[i] = outcome{code, body, decision, err}
		}()
	}
	workers.Wait()

	for i, phase := range []string{"closed", "anonymous-fallback", "replay-store-required"} {
		got, expected, anonymous := outcomes[i], http.StatusServiceUnavailable, 0
		if i == 1 {
			expected, anonymous = http.StatusOK, 1
		}
		if got.err != nil || got.status != expected || (i == 1 && (got.body != "anonymous" || got.decision != "quota-unavailable")) {
			return fmt.Errorf("unexpected Redis outage outcome for %s: %+v", phase, got)
		}
		fmt.Printf("redis,%s,1,0,%d,%d,,%d\n", phase, anonymous, 1-anonymous, time.Since(start).Milliseconds())
	}
	for {
		status, body, _, err := lab.Request(replicas[0].URL, "second", key)
		if err == nil && status == http.StatusOK && body == lab.Agent {
			fmt.Printf("redis,recovered,1,1,0,0,,%d\n", time.Since(start).Milliseconds())
			return nil
		}
		if time.Since(start) > 4*time.Second {
			return fmt.Errorf("Redis did not recover after the pause")
		}
		time.Sleep(25 * time.Millisecond)
	}
}
