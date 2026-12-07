// Package cache stores the answers of the GitHub client in Redis: it is the Cache of libs/githubclient (ADR-0020).
package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// timeoutRedis bounds every call: the cache only saves requests to GitHub, so a hanging Redis must not delay one by
// more than this. The library treats the failure as a miss.
const timeoutRedis = 200 * time.Millisecond

// RedisCache keeps the values in Redis with a TTL.
type RedisCache struct {
	redis redis.Cmdable
}

// NewRedisCache returns a RedisCache on top of client.
func NewRedisCache(client redis.Cmdable) *RedisCache {
	return &RedisCache{redis: client}
}

// Get returns the value under key; a missing key is not an error.
func (c *RedisCache) Get(ctx context.Context, key string) (string, bool, error) {
	const op = "RedisCache.Get"

	ctx, cancel := context.WithTimeout(ctx, timeoutRedis)
	defer cancel()

	value, err := c.redis.Get(ctx, key).Result()
	switch {
	case errors.Is(err, redis.Nil):
		return "", false, nil
	case err != nil:
		return "", false, fmt.Errorf("%s: %w", op, err)
	default:
		return value, true, nil
	}
}

// Set stores value under key for ttl.
func (c *RedisCache) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	const op = "RedisCache.Set"

	ctx, cancel := context.WithTimeout(ctx, timeoutRedis)
	defer cancel()

	if err := c.redis.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return nil
}
