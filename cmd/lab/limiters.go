package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/gateway"
	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
	"github.com/redis/go-redis/v9"
)

func (s *session) compareLimiters(rounds, window, attempts, limit int) error {
	store := redis.NewClient(&redis.Options{Addr: s.redis})
	defer store.Close()
	out := csv.NewWriter(os.Stdout)
	if err := out.Write([]string{"round", "algorithm", "phase", "start_ms", "elapsed_ms", "attempts", "allowed", "limited", "p99_ms", "redis_script_calls", "redis_key_bytes"}); err != nil {
		return err
	}
	algorithms := []gateway.Limiter{gateway.FixedWindow, gateway.TokenBucket, gateway.GCRA}
	for round := 1; round <= rounds; round++ {
		for i := range algorithms {
			algorithm := algorithms[(i+round-1)%len(algorithms)]
			if err := s.compareLimiter(store, out, algorithm, round, window, attempts, limit); err != nil {
				return err
			}
			out.Flush()
			if err := out.Error(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *session) compareLimiter(store *redis.Client, out *csv.Writer, algorithm gateway.Limiter, round, window, attempts, limit int) error {
	prefix := fmt.Sprintf("%s:%s-%d", s.ns, algorithm, round)
	key := prefix + ":enforce:"
	if algorithm != gateway.FixedWindow {
		key += string(algorithm) + ":"
	}
	key += lab.Agent
	targets := [2]string{}
	for i := range targets {
		replica, err := s.site.StartGateway(s.binary, s.redis, prefix, lab.GatewayOptions{
			CacheSeconds: 60, WindowSeconds: window, BotLimit: limit, AnonymousLimit: 1, QuotaAlgorithm: string(algorithm),
		})
		if err != nil {
			return err
		}
		defer replica.Close()
		targets[i] = replica.URL
	}

	start := time.Now()
	interval := time.Duration(window) * time.Second
	for i, phase := range []string{"cold", "half-window", "refilled"} {
		offset := time.Duration(i) * interval / 2
		if phase == "refilled" {
			offset = 2 * interval
		}
		time.Sleep(time.Until(start.Add(offset)))
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		err := s.measureLimiterBurst(ctx, store, out, algorithm, phase, key, round, attempts, limit, start, targets)
		cancel()
		if err != nil {
			return fmt.Errorf("%s %s: %w", algorithm, phase, err)
		}
	}
	return nil
}

func (s *session) measureLimiterBurst(ctx context.Context, store *redis.Client, out *csv.Writer, algorithm gateway.Limiter, phase, key string, round, attempts, limit int, start time.Time, targets [2]string) error {
	callsBefore, err := quotaScriptCalls(ctx, store)
	if err != nil {
		return err
	}
	statuses := make([]int, attempts)
	latencies := make([]time.Duration, attempts)
	var workers sync.WaitGroup
	release := make(chan struct{})
	signer := s.site.Key("first")
	for i := range statuses {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-release
			sent := time.Now()
			status, identity, _, err := lab.Request(targets[i%len(targets)], "first", signer)
			latencies[i] = time.Since(sent)
			if err == nil && (status == http.StatusTooManyRequests || (status == http.StatusOK && identity == lab.Agent)) {
				statuses[i] = status
			}
		}()
	}
	began := time.Now()
	close(release)
	workers.Wait()
	elapsed := time.Since(began)
	allowed, limited := 0, 0
	for _, status := range statuses {
		switch status {
		case http.StatusOK:
			allowed++
		case http.StatusTooManyRequests:
			limited++
		default:
			return fmt.Errorf("unexpected response in quota comparison")
		}
	}
	if algorithm == gateway.FixedWindow {
		expected := limit
		if phase == "half-window" {
			expected = 0
		}
		if allowed != expected {
			return fmt.Errorf("fixed window admitted %d, expected %d", allowed, expected)
		}
	} else if phase == "half-window" {
		if allowed == 0 || allowed >= limit {
			return fmt.Errorf("expected partial refill, admitted %d", allowed)
		}
	} else if allowed < limit {
		return fmt.Errorf("expected a full initial burst, admitted %d", allowed)
	}

	callsAfter, err := quotaScriptCalls(ctx, store)
	if err != nil {
		return err
	}
	size, err := store.MemoryUsage(ctx, key).Result()
	if err != nil {
		return err
	}
	return out.Write([]string{
		strconv.Itoa(round), string(algorithm), phase,
		strconv.FormatInt(began.Sub(start).Milliseconds(), 10), strconv.FormatInt(elapsed.Milliseconds(), 10),
		strconv.Itoa(attempts), strconv.Itoa(allowed), strconv.Itoa(limited), percentile(latencies, 99),
		strconv.FormatInt(callsAfter-callsBefore, 10), strconv.FormatInt(size, 10),
	})
}
