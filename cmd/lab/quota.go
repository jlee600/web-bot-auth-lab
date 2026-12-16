package main

import (
	"context"
	"crypto/ed25519"
	"encoding/csv"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jlee600/web-bot-auth-gateway/internal/lab"
	"github.com/redis/go-redis/v9"
)

type quotaPolicy struct {
	identity string
	limit    int
	key      ed25519.PrivateKey
}

type quotaCount struct {
	allowed, limited, unexpected int
}

func runQuotaBurst(targets [2]string, policies []quotaPolicy, attempts int) [][2]quotaCount {
	outcomes := make([][2][]int, len(policies))
	start := make(chan struct{})
	var workers sync.WaitGroup

	for i, policy := range policies {
		for j, target := range targets {
			statuses := make([]int, attempts)
			outcomes[i][j] = statuses
			for k := range statuses {
				workers.Add(1)
				go func() {
					defer workers.Done()
					<-start
					status, body, _, err := lab.Request(target, "first", policy.key)
					switch {
					case err != nil:
						return
					case status == http.StatusOK && body == policy.identity:
						statuses[k] = http.StatusOK
					case status == http.StatusTooManyRequests:
						statuses[k] = http.StatusTooManyRequests
					}
				}()
			}
		}
	}
	close(start)
	workers.Wait()

	results := make([][2]quotaCount, len(policies))
	for i, identity := range outcomes {
		for j, statuses := range identity {
			count := &results[i][j]
			for _, status := range statuses {
				switch status {
				case http.StatusOK:
					count.allowed++
				case http.StatusTooManyRequests:
					count.limited++
				default:
					count.unexpected++
				}
			}
		}
	}
	return results
}

func waitForQuotaExpiry(ctx context.Context, client *redis.Client, keys []string) error {
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		remaining, err := client.Exists(ctx, keys...).Result()
		if err != nil || remaining == 0 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func quotaScriptCalls(ctx context.Context, client *redis.Client) (int64, error) {
	info, err := client.Info(ctx, "commandstats").Result()
	if err != nil {
		return 0, err
	}
	var total int64
	for _, line := range strings.Split(info, "\n") {
		command, fields, found := strings.Cut(line, ":calls=")
		if !found || (command != "cmdstat_evalsha" && command != "cmdstat_eval") {
			continue
		}
		calls, _, _ := strings.Cut(fields, ",")
		n, err := strconv.ParseInt(calls, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse Redis %s stats: %w", command, err)
		}
		total += n
	}
	return total, nil
}

func (s *session) measureQuota(rounds, window, attempts, botLimit, anonymousLimit int) error {
	namespace := s.ns + ":quota"
	client := redis.NewClient(&redis.Options{Addr: s.redis})
	defer client.Close()
	policies := []quotaPolicy{{lab.Agent, botLimit, s.site.Key("first")}, {"anonymous", anonymousLimit, nil}}
	keys := []string{namespace + ":enforce:" + lab.Agent, namespace + ":enforce:anonymous"}

	var targets [2]string
	for i := range targets {
		replica, err := s.site.StartGateway(s.binary, s.redis, namespace, lab.GatewayOptions{
			CacheSeconds: 60, WindowSeconds: window, BotLimit: botLimit, AnonymousLimit: anonymousLimit,
		})
		if err != nil {
			return err
		}
		s.replicas = append(s.replicas, replica)
		targets[i] = replica.URL
	}
	out := csv.NewWriter(os.Stdout)
	if err := out.Write([]string{
		"round", "window_seconds", "identity", "limit", "requests", "replica_1_allowed", "replica_2_allowed",
		"allowed", "limited", "unexpected", "over_limit", "redis_counter", "redis_script_calls_both_identities",
	}); err != nil {
		return err
	}

	for round := 1; round <= rounds; round++ {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(window+8)*time.Second)
		err := measureQuotaWindow(ctx, out, client, keys, round, window, attempts, targets, policies)
		cancel()
		if err != nil {
			return fmt.Errorf("quota round %d: %w", round, err)
		}
	}
	return nil
}

func measureQuotaWindow(ctx context.Context, out *csv.Writer, client *redis.Client, keys []string, round, window, attempts int, targets [2]string, policies []quotaPolicy) error {
	if err := waitForQuotaExpiry(ctx, client, keys); err != nil {
		return fmt.Errorf("wait for previous window: %w", err)
	}
	before, err := quotaScriptCalls(ctx, client)
	if err != nil {
		return err
	}
	start := time.Now()
	results := runQuotaBurst(targets, policies, attempts)
	counters, err := client.MGet(ctx, keys...).Result()
	if err != nil {
		return err
	}
	if time.Since(start) >= time.Duration(window)*time.Second {
		return fmt.Errorf("request burst and counter read did not fit into one quota window")
	}
	after, err := quotaScriptCalls(ctx, client)
	if err != nil {
		return err
	}

	valid := true
	for i, policy := range policies {
		a, b := results[i][0], results[i][1]
		allowed, limited := a.allowed+b.allowed, a.limited+b.limited
		unexpected := a.unexpected + b.unexpected
		counter, _ := counters[i].(string)
		if err := out.Write([]string{
			strconv.Itoa(round), strconv.Itoa(window), policy.identity, strconv.Itoa(policy.limit), strconv.Itoa(attempts * 2),
			strconv.Itoa(a.allowed), strconv.Itoa(b.allowed), strconv.Itoa(allowed), strconv.Itoa(limited),
			strconv.Itoa(unexpected), strconv.Itoa(max(0, allowed-policy.limit)), counter, strconv.FormatInt(after-before, 10),
		}); err != nil {
			return err
		}
		valid = valid && allowed == policy.limit && limited == attempts*2-policy.limit && unexpected == 0 &&
			counter == strconv.Itoa(attempts*2)
	}
	out.Flush()
	if err := out.Error(); err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("shared quotas or Redis counters did not match expectations")
	}
	return nil
}
