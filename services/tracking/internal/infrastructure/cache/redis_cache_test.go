package cache_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/ReilEgor/GitHubRepoNotifier/libs/githubclient"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/infrastructure/cache"
)

// The adapter is the Cache of the library; the build fails if the contract drifts.
var _ githubclient.Cache = (*cache.RedisCache)(nil)

func newCache(t *testing.T) (*cache.RedisCache, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr(), ContextTimeoutEnabled: true})
	t.Cleanup(func() { assert.NoError(t, client.Close()) })
	return cache.NewRedisCache(client), mr
}

func TestRedisCache_Get(t *testing.T) {
	ctx := context.Background()

	t.Run("success - a missing key is a miss, not an error", func(t *testing.T) {
		c, _ := newCache(t)

		value, ok, err := c.Get(ctx, "release:golang/go")

		require.NoError(t, err)
		assert.False(t, ok)
		assert.Empty(t, value)
	})

	t.Run("success - a stored value is returned until its TTL passes", func(t *testing.T) {
		c, mr := newCache(t)
		require.NoError(t, c.Set(ctx, "release:golang/go", "go1.25.3", 5*time.Minute))

		value, ok, err := c.Get(ctx, "release:golang/go")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "go1.25.3", value)
		assert.Equal(t, 5*time.Minute, mr.TTL("release:golang/go"))

		mr.FastForward(5 * time.Minute)
		_, ok, err = c.Get(ctx, "release:golang/go")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("error - Redis down is an error, so the library can log it", func(t *testing.T) {
		c, mr := newCache(t)
		mr.Close()

		_, ok, err := c.Get(ctx, "release:golang/go")

		require.ErrorContains(t, err, "RedisCache.Get")
		assert.False(t, ok)
		require.ErrorContains(t, c.Set(ctx, "release:golang/go", "v1", time.Minute), "RedisCache.Set")
	})
}

func TestRedisCache_timeout(t *testing.T) {
	// A server that accepts connections and never answers: without the timeout the call would hang.
	lis, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, lis.Close()) })
	go func() {
		for {
			conn, acceptErr := lis.Accept()
			if acceptErr != nil {
				return
			}
			t.Cleanup(func() { assert.NoError(t, conn.Close()) })
		}
	}()
	client := redis.NewClient(&redis.Options{Addr: lis.Addr().String(), ContextTimeoutEnabled: true, MaxRetries: -1})
	t.Cleanup(func() { assert.NoError(t, client.Close()) })
	c := cache.NewRedisCache(client)

	start := time.Now()
	_, _, err = c.Get(context.Background(), "release:golang/go")

	require.Error(t, err)
	assert.Less(t, time.Since(start), time.Second, "a hanging Redis is given up after the cache timeout")
}
