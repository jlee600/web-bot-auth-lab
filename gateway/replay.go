package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/redis/go-redis/v9"
)

// Remember records a verified nonce and reports whether this was its first use.
type Remember func(context.Context, string, string, time.Time) (bool, error)

func RedisReplay(client *redis.Client, namespace string) Remember {
	return func(ctx context.Context, agent, nonce string, expires time.Time) (bool, error) {
		// Keep the key briefly beyond signature expiry for small clock differences.
		remaining := time.Until(expires) + 2*time.Second
		if remaining <= 0 {
			return false, nil
		}
		digest := sha256.Sum256([]byte(agent + "\x00" + nonce))
		return client.SetNX(ctx, namespace+":nonce:"+hex.EncodeToString(digest[:]), "1", remaining).Result()
	}
}
