package githubclient_test

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ReilEgor/GitHubRepoNotifier/libs/githubclient"
)

func TestClient_CheckRepository(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name      string
		handler   http.HandlerFunc
		wantErr   error
		wantOther bool
		wantCalls int64
	}{
		{name: "success - exists", handler: status(200), wantCalls: 1},
		{name: "error - not found", handler: status(404), wantErr: githubclient.ErrNotFound, wantCalls: 1},
		{
			name:      "error - 429 is a rate limit and is not retried",
			handler:   status(429),
			wantErr:   githubclient.ErrRateLimited,
			wantCalls: 1,
		},
		{
			name: "error - 403 without requests left is a rate limit and is not retried",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.WriteHeader(403)
			},
			wantErr: githubclient.ErrRateLimited, wantCalls: 1,
		},
		{
			name:      "error - other 403 is a refusal, not a rate limit, and is not retried",
			handler:   status(403),
			wantOther: true,
			wantCalls: 1,
		},
		{name: "error - 401 is not retried", handler: status(401), wantOther: true, wantCalls: 1},
		{
			name:      "error - 500 is retried and then unavailable",
			handler:   status(500),
			wantErr:   githubclient.ErrUnavailable,
			wantCalls: 3,
		},
		{
			name: "error - slow answer times out on every attempt",
			handler: func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-time.After(2 * time.Second):
				case <-r.Context().Done():
				}
				w.WriteHeader(200)
			},
			wantErr: githubclient.ErrUnavailable, wantCalls: 3,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake(t, tt.handler)

			err := f.client(t, "").CheckRepository(ctx, "golang/go")

			switch {
			case tt.wantErr != nil:
				require.ErrorIs(t, err, tt.wantErr)
			case tt.wantOther:
				require.Error(t, err)
				for _, known := range []error{
					githubclient.ErrNotFound, githubclient.ErrNoRelease,
					githubclient.ErrRateLimited, githubclient.ErrUnavailable,
				} {
					require.NotErrorIs(t, err, known)
				}
			default:
				require.NoError(t, err)
			}
			assert.Equal(t, tt.wantCalls, f.calls.Load())
		})
	}

	t.Run("success - recovers when a retry succeeds", func(t *testing.T) {
		var n atomic.Int64
		f := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
			if n.Add(1) < 3 {
				w.WriteHeader(502)
				return
			}
			w.WriteHeader(200)
		})

		require.NoError(t, f.client(t, "").CheckRepository(ctx, "golang/go"))
		assert.Equal(t, int64(3), f.calls.Load())
	})

	t.Run("success - uses HEAD on the repository path", func(t *testing.T) {
		var method, path string
		f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
			method, path = r.Method, r.URL.Path
			w.WriteHeader(200)
		})

		require.NoError(t, f.client(t, "").CheckRepository(ctx, "golang/go"))
		assert.Equal(t, http.MethodHead, method)
		assert.Equal(t, "/repos/golang/go", path)
	})

	t.Run("error - canceled context stops at once without retries", func(t *testing.T) {
		f := newFake(t, status(500))
		canceled, cancel := context.WithCancel(ctx)
		cancel()

		err := f.client(t, "").CheckRepository(canceled, "golang/go")

		require.ErrorIs(t, err, context.Canceled)
		assert.NotErrorIs(t, err, githubclient.ErrUnavailable)
	})
}

func TestClient_LatestRelease(t *testing.T) {
	ctx := context.Background()

	t.Run("success - tag returned with GET", func(t *testing.T) {
		var method, path string
		f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
			method, path = r.Method, r.URL.Path
			body(`{"tag_name":"go1.25.3"}`)(w, r)
		})

		got, err := f.client(t, "").LatestRelease(ctx, "golang/go")

		require.NoError(t, err)
		assert.Equal(t, githubclient.Release{TagName: "go1.25.3"}, got)
		assert.Equal(t, http.MethodGet, method)
		assert.Equal(t, "/repos/golang/go/releases/latest", path)
	})

	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantErr error
	}{
		{name: "error - no releases", handler: status(404), wantErr: githubclient.ErrNoRelease},
		{
			name:    "error - answer without a tag counts as no release",
			handler: body(`{}`),
			wantErr: githubclient.ErrNoRelease,
		},
		{name: "error - rate limit", handler: status(429), wantErr: githubclient.ErrRateLimited},
		{name: "error - unavailable", handler: status(503), wantErr: githubclient.ErrUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake(t, tt.handler)

			_, err := f.client(t, "").LatestRelease(ctx, "golang/go")

			require.ErrorIs(t, err, tt.wantErr)
		})
	}

	t.Run("error - malformed json", func(t *testing.T) {
		f := newFake(t, body(`{`))

		_, err := f.client(t, "").LatestRelease(ctx, "golang/go")

		require.Error(t, err)
		assert.NotErrorIs(t, err, githubclient.ErrNoRelease)
	})

	t.Run("error - other 4xx is not one of the known errors", func(t *testing.T) {
		f := newFake(t, status(401))

		_, err := f.client(t, "").LatestRelease(ctx, "golang/go")

		require.ErrorContains(t, err, "unexpected status 401")
	})
}

func TestClient_cache(t *testing.T) {
	ctx := context.Background()
	release := func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(200)
			return
		}
		body(`{"tag_name":"v1"}`)(w, r)
	}

	t.Run("success - repeated calls are served from the cache with the policy TTLs", func(t *testing.T) {
		f := newFake(t, release)
		cache := newMemCache()
		c := f.clientWith(t, f.testConfig(""), githubclient.Deps{Cache: cache})

		for range 3 {
			require.NoError(t, c.CheckRepository(ctx, "golang/go"))
			got, err := c.LatestRelease(ctx, "golang/go")
			require.NoError(t, err)
			assert.Equal(t, "v1", got.TagName)
		}

		assert.Equal(t, int64(2), f.calls.Load(), "one HEAD and one GET")
		assert.Equal(t, time.Minute, cache.ttl("repo_exists:golang/go"))
		assert.Equal(t, 5*time.Minute, cache.ttl("release:golang/go"))
	})

	t.Run("success - configured TTLs replace the defaults", func(t *testing.T) {
		f := newFake(t, release)
		cache := newMemCache()
		cfg := f.testConfig("")
		cfg.ExistsTTL, cfg.ReleaseTTL = 2*time.Second, 3*time.Second
		c := f.clientWith(t, cfg, githubclient.Deps{Cache: cache})

		require.NoError(t, c.CheckRepository(ctx, "golang/go"))
		_, err := c.LatestRelease(ctx, "golang/go")
		require.NoError(t, err)

		assert.Equal(t, 2*time.Second, cache.ttl("repo_exists:golang/go"))
		assert.Equal(t, 3*time.Second, cache.ttl("release:golang/go"))
	})

	t.Run("success - an expired entry is asked again", func(t *testing.T) {
		f := newFake(t, release)
		cache := newMemCache()
		c := f.clientWith(t, f.testConfig(""), githubclient.Deps{Cache: cache})
		require.NoError(t, c.CheckRepository(ctx, "golang/go"))

		cache.expire("repo_exists:golang/go")
		require.NoError(t, c.CheckRepository(ctx, "golang/go"))

		assert.Equal(t, int64(2), f.calls.Load())
	})

	t.Run("error - a missing repository or release is not cached", func(t *testing.T) {
		f := newFake(t, status(404))
		cache := newMemCache()
		c := f.clientWith(t, f.testConfig(""), githubclient.Deps{Cache: cache})

		for range 2 {
			require.ErrorIs(t, c.CheckRepository(ctx, "golang/go"), githubclient.ErrNotFound)
			_, err := c.LatestRelease(ctx, "golang/go")
			require.ErrorIs(t, err, githubclient.ErrNoRelease)
		}

		assert.Equal(t, int64(4), f.calls.Load())
		assert.Empty(t, cache.values)
	})

	t.Run("success - a failing cache is logged and GitHub answers", func(t *testing.T) {
		f := newFake(t, release)
		cache := newMemCache()
		cache.failing = true
		logger, records := logRecords(t)
		c := f.clientWith(t, f.testConfig(""), githubclient.Deps{Cache: cache, Logger: logger})

		for range 2 {
			require.NoError(t, c.CheckRepository(ctx, "golang/go"))
		}

		assert.Equal(t, int64(2), f.calls.Load())
		logs := records()
		assert.Contains(t, logs, "github cache read failed, asking GitHub")
		assert.Contains(t, logs, "github cache write failed")
	})

	t.Run("success - without a cache every call goes to GitHub", func(t *testing.T) {
		f := newFake(t, release)
		c := f.client(t, "")

		for range 2 {
			_, err := c.LatestRelease(ctx, "golang/go")
			require.NoError(t, err)
		}

		assert.Equal(t, int64(2), f.calls.Load())
	})
}
