package limiter

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisStore struct {
	client *redis.Client
	cfg    Config
	script *redis.Script
}

func NewRedisStore(client *redis.Client, cfg Config) *RedisStore {
	return &RedisStore{
		client: client,
		cfg:    cfg,
		script: redis.NewScript(tokenBucketLua),
	}
}

func (r *RedisStore) Allow(ctx context.Context, key string) (Decision, error) {
	nowMs := time.Now().UnixMilli()
	ttlSec := int64(r.cfg.RedisTTL.Seconds())
	if ttlSec < 1 {
		ttlSec = 60
	}

	res, err := r.script.Run(ctx, r.client, []string{"rl:" + key}, nowMs, r.cfg.Capacity, r.cfg.RefillRate, ttlSec).Result()
	if err != nil {
		return Decision{}, err
	}

	arr, ok := res.([]interface{})
	if !ok || len(arr) < 4 {
		return Decision{Allowed: false}, nil
	}

	allowedNum := toInt64(arr[0])
	remaining := toInt64(arr[1])
	retryMs := toInt64(arr[2])
	limit := toInt64(arr[3])

	dec := Decision{
		Allowed:      allowedNum == 1,
		Limit:        limit,
		Remaining:    remaining,
		RetryAfter:   time.Duration(retryMs) * time.Millisecond,
		FromFallback: false,
	}
	return dec, nil
}

func toInt64(v interface{}) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}
