package githubclient_test

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ReilEgor/GitHubRepoNotifier/libs/githubclient"
)

func TestNew(t *testing.T) {
	logger := slog.New(slog.DiscardHandler)

	tests := []struct {
		name    string
		deps    githubclient.Deps
		wantErr string
	}{
		{
			name: "success - doer and logger are enough",
			deps: githubclient.Deps{Doer: http.DefaultClient, Logger: logger},
		},
		{name: "error - no doer", deps: githubclient.Deps{Logger: logger}, wantErr: "deps.Doer is required"},
		{
			name:    "error - no logger",
			deps:    githubclient.Deps{Doer: http.DefaultClient},
			wantErr: "deps.Logger is required",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := githubclient.New(githubclient.Config{}, tt.deps)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				assert.Nil(t, c)
				return
			}
			require.NoError(t, err)
			assert.NotNil(t, c)
		})
	}
}

func TestDefaultConfig(t *testing.T) {
	assert.Equal(t, githubclient.Config{
		BaseURL:    "https://api.github.com",
		UserAgent:  "githubclient",
		Timeout:    3 * time.Second,
		Attempts:   3,
		Backoff:    200 * time.Millisecond,
		ExistsTTL:  time.Minute,
		ReleaseTTL: 5 * time.Minute, // NFR-6: the release is asked again after 5 minutes at the latest.
	}, githubclient.DefaultConfig())
}

func TestConfig_defaults(t *testing.T) {
	ctx := context.Background()

	t.Run("success - a zero config retries 3 times with pauses of 200 and 400 ms", func(t *testing.T) {
		f := newFake(t, status(http.StatusBadGateway))
		cfg := githubclient.Config{BaseURL: f.srv.URL}
		start := time.Now()

		err := f.clientWith(t, cfg, githubclient.Deps{}).CheckRepository(ctx, "golang/go")

		require.ErrorIs(t, err, githubclient.ErrUnavailable)
		assert.Equal(t, int64(3), f.calls.Load())
		assert.GreaterOrEqual(t, time.Since(start), 600*time.Millisecond)
	})

	t.Run("success - set fields are kept", func(t *testing.T) {
		f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-time.After(time.Second):
			case <-r.Context().Done():
			}
			w.WriteHeader(http.StatusOK)
		})
		cfg := githubclient.Config{BaseURL: f.srv.URL, Attempts: 1, Timeout: 50 * time.Millisecond}
		start := time.Now()

		err := f.clientWith(t, cfg, githubclient.Deps{}).CheckRepository(ctx, "golang/go")

		require.ErrorIs(t, err, githubclient.ErrUnavailable)
		assert.Equal(t, int64(1), f.calls.Load(), "one attempt as configured")
		assert.Less(t, time.Since(start), 900*time.Millisecond, "the attempt is cut at the configured timeout")
	})

	t.Run("success - a negative value takes the default", func(t *testing.T) {
		f := newFake(t, status(http.StatusBadGateway))
		cfg := githubclient.Config{BaseURL: f.srv.URL, Attempts: -1, Timeout: -1, Backoff: -1}

		err := f.clientWith(t, cfg, githubclient.Deps{}).CheckRepository(ctx, "golang/go")

		require.ErrorIs(t, err, githubclient.ErrUnavailable)
		assert.Equal(t, int64(3), f.calls.Load())
	})
}

func TestClient_requestHeaders(t *testing.T) {
	var got http.Header
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	})
	cfg := f.testConfig("secret")
	cfg.UserAgent = "reponotifier-test"
	cfg.BaseURL += "/"

	require.NoError(t, f.clientWith(t, cfg, githubclient.Deps{}).CheckRepository(context.Background(), "golang/go"))

	assert.Equal(t, "Bearer secret", got.Get("Authorization"))
	assert.Equal(t, "reponotifier-test", got.Get("User-Agent"))
	assert.Equal(t, "application/vnd.github+json", got.Get("Accept"))
	assert.Equal(t, "2022-11-28", got.Get("X-GitHub-Api-Version"))
}

func TestClient_withoutToken(t *testing.T) {
	var auth []string
	f := newFake(t, func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Values("Authorization")
		w.WriteHeader(http.StatusOK)
	})

	require.NoError(t, f.client(t, "").CheckRepository(context.Background(), "golang/go"))

	assert.Empty(t, auth, "without a token no Authorization header is sent")
}
