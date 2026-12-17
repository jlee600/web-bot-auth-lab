package main

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
)

func (s *session) checkReplay(rounds, attempts int) error {
	fmt.Println("round,protection,fresh_requests,fresh_p99_ms,duplicate_responses,rejected_duplicates")
	for round := 1; round <= rounds; round++ {
		for _, enabled := range []bool{round%2 == 0, round%2 != 0} {
			if err := s.measureReplay(round, attempts, enabled); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *session) measureReplay(round, attempts int, enabled bool) error {
	prefix := fmt.Sprintf("%s:replay-%d-%t", s.ns, round, enabled)
	var urls [2]string
	for i := range urls {
		replica, err := s.site.StartGateway(s.binary, s.redis, prefix, lab.GatewayOptions{
			CacheSeconds: 60, WindowSeconds: 60, BotLimit: 100000, AnonymousLimit: 100000, ReplayProtection: enabled,
		})
		if err != nil {
			return err
		}
		defer replica.Close()
		urls[i] = replica.URL
	}

	key := s.site.Key("first")
	for i, endpoint := range urls {
		status, identity, _, err := lab.SignedRequest(endpoint, "first", key, time.Now(), fmt.Sprintf("warmup-nonce-%08d", i))
		if err != nil || status != http.StatusOK || identity != lab.Agent {
			return fmt.Errorf("replay warmup failed on replica %d: status %d, %v", i+1, status, err)
		}
	}
	if enabled {
		status, _, _, err := lab.Request(urls[0], "first", key)
		if err != nil || status != http.StatusUnauthorized {
			return fmt.Errorf("missing nonce returned %d, expected 401: %v", status, err)
		}
	}

	fresh := make([]time.Duration, attempts)
	for i := range fresh {
		started := time.Now()
		status, identity, _, err := lab.SignedRequest(urls[i%2], "first", key, started, fmt.Sprintf("fresh-nonce-%08d", i))
		fresh[i] = time.Since(started)
		if err != nil || status != http.StatusOK || identity != lab.Agent {
			return fmt.Errorf("fresh nonce returned %d, expected verified 200: %v", status, err)
		}
	}

	rejected := 0
	for i := 0; i < attempts; i++ {
		signedAt := time.Now()
		nonce := fmt.Sprintf("pair-nonce-%08d", i)
		var status [2]int
		var wg sync.WaitGroup
		start := make(chan struct{})
		for j, endpoint := range urls {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				code, identity, _, err := lab.SignedRequest(endpoint, "first", key, signedAt, nonce)
				if err == nil && (code != http.StatusOK || identity == lab.Agent) {
					status[j] = code
				}
			}()
		}
		close(start)
		wg.Wait()
		if enabled && ((status[0] == http.StatusOK && status[1] == http.StatusConflict) ||
			(status[0] == http.StatusConflict && status[1] == http.StatusOK)) {
			rejected++
		} else if enabled || status != [2]int{http.StatusOK, http.StatusOK} {
			return fmt.Errorf("unexpected replay outcomes on the two replicas: %v", status)
		}
	}

	fmt.Printf("%d,%t,%d,%s,%d,%d\n", round, enabled, attempts, percentile(fresh, 99), attempts, rejected)
	return nil
}
