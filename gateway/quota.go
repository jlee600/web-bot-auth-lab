package gateway

import (
	"context"
	"github.com/redis/go-redis/v9"
	"time"
)

type Allow func(context.Context, string, int) (bool, error)

var countRequest = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return count
`)

func RedisQuota(client *redis.Client, prefix string, window time.Duration) Allow {
	return func(ctx context.Context, id string, limit int) (bool, error) {
		n, e := countRequest.Run(ctx, client, []string{prefix + ":" + id}, window.Milliseconds()).Int64()
		return n <= int64(limit), e
	}
}
