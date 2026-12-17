package gateway

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type Allow func(context.Context, string, int) (bool, error)

type Limiter string

const (
	FixedWindow Limiter = "fixed-window"
	TokenBucket Limiter = "token-bucket"
	GCRA        Limiter = "gcra"
)

func ParseLimiter(name string) (Limiter, error) {
	switch Limiter(name) {
	case "", FixedWindow:
		return FixedWindow, nil
	case TokenBucket, GCRA:
		return Limiter(name), nil
	default:
		return "", fmt.Errorf("unknown quota algorithm %q", name)
	}
}

var fixedWindow = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
if count <= tonumber(ARGV[2]) then return 1 end
return 0
`)

// Credit is measured in token-microseconds. A request costs one full window
// of credit, and each microsecond replenishes limit units of credit.
var tokenBucket = redis.NewScript(`
local window, limit = tonumber(ARGV[1]), tonumber(ARGV[2])
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000000 + tonumber(t[2])
local state = redis.call('HMGET', KEYS[1], 'credit', 'updated')
local credit = limit * window
local updated = now
if state[1] then
  updated = math.max(now, tonumber(state[2]))
  credit = math.min(credit, tonumber(state[1]) + math.min(window, updated - tonumber(state[2])) * limit)
end
if credit < window then return 0 end
redis.call('HSET', KEYS[1], 'credit', string.format('%.0f', credit - window), 'updated', string.format('%.0f', updated))
redis.call('PEXPIRE', KEYS[1], math.ceil((window + updated - now) / 1000))
return 1
`)

var gcra = redis.NewScript(`
local window, limit = tonumber(ARGV[1]), tonumber(ARGV[2])
local interval = math.ceil(window / limit)
local t = redis.call('TIME')
local now = tonumber(t[1]) * 1000000 + tonumber(t[2])
local scheduled = tonumber(redis.call('GET', KEYS[1])) or now
local nextArrival = math.max(now, scheduled) + interval
local tolerance = interval * limit
if nextArrival - now > tolerance then return 0 end
redis.call('SET', KEYS[1], string.format('%.0f', nextArrival), 'PX', math.ceil((nextArrival - now) / 1000))
return 1
`)

func RedisQuota(client *redis.Client, prefix string, window time.Duration) Allow {
	return RedisLimiter(client, prefix, window, FixedWindow)
}

func RedisLimiter(client *redis.Client, prefix string, window time.Duration, algorithm Limiter) Allow {
	script, units := fixedWindow, window.Milliseconds()
	switch algorithm {
	case TokenBucket:
		script, units = tokenBucket, window.Microseconds()
		prefix += ":" + string(algorithm)
	case GCRA:
		script, units = gcra, window.Microseconds()
		prefix += ":" + string(algorithm)
	}
	return func(ctx context.Context, id string, limit int) (bool, error) {
		if limit < 1 || units < 1 || (algorithm != FixedWindow && (limit > 1_000_000 || window > time.Hour)) {
			return false, fmt.Errorf("invalid quota limit or window")
		}
		n, err := script.Run(ctx, client, []string{prefix + ":" + id}, units, limit).Int64()
		return n == 1, err
	}
}
