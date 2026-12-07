package githubclient_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ReilEgor/GitHubRepoNotifier/libs/githubclient"
)

func TestClient_circuitBreaker(t *testing.T) {
	ctx := context.Background()

	t.Run("success - a failed series is one failure, so two failed series keep it closed", func(t *testing.T) {
		f := newFake(t, status(500))
		c := f.client(t, "")

		for range 2 {
			require.ErrorIs(t, c.CheckRepository(ctx, "golang/go"), githubclient.ErrUnavailable)
		}
		assert.Equal(t, int64(6), f.calls.Load(), "two series of three attempts")

		require.ErrorIs(t, c.CheckRepository(ctx, "golang/go"), githubclient.ErrUnavailable)
		assert.Equal(t, int64(9), f.calls.Load(), "the third series still reaches GitHub")
	})

	t.Run("error - three failed series open it and the next call never reaches GitHub", func(t *testing.T) {
		f := newFake(t, status(500))
		c := f.client(t, "")
		for range 3 {
			require.ErrorIs(t, c.CheckRepository(ctx, "golang/go"), githubclient.ErrUnavailable)
		}
		before := f.calls.Load()

		err := c.CheckRepository(ctx, "golang/go")

		require.ErrorIs(t, err, githubclient.ErrUnavailable)
		assert.Equal(t, before, f.calls.Load())
	})

	t.Run("success - calls the caller canceled are not GitHub failures and never open it", func(t *testing.T) {
		f := newFake(t, status(200))
		c := f.client(t, "")
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		for range 3 {
			require.ErrorIs(t, c.CheckRepository(canceled, "golang/go"), context.Canceled)
		}

		require.NoError(t, c.CheckRepository(ctx, "golang/go"))
		assert.Equal(t, int64(1), f.calls.Load())
	})

	t.Run("success - answers that prove GitHub is up never open it", func(t *testing.T) {
		f := newFake(t, status(404))
		c := f.client(t, "")

		for range 10 {
			require.ErrorIs(t, c.CheckRepository(ctx, "golang/go"), githubclient.ErrNotFound)
		}
		assert.Equal(t, int64(10), f.calls.Load())
	})
}

func TestClient_circuitBreakerLogs(t *testing.T) {
	logger, records := logRecords(t)
	f := newFake(t, status(500))
	c := f.clientWith(t, f.testConfig(""), githubclient.Deps{
		Logger:      logger,
		BaseContext: func() context.Context { return context.WithValue(context.Background(), ctxKey{}, "system") },
	})
	for range 3 {
		require.ErrorIs(t, c.CheckRepository(context.Background(), "golang/go"), githubclient.ErrUnavailable)
	}

	ctx := context.WithValue(context.Background(), ctxKey{}, "req-77")
	require.ErrorIs(t, c.CheckRepository(ctx, "golang/go"), githubclient.ErrUnavailable)

	logs := records()
	change := logs["circuit breaker state changed"]
	require.NotNil(t, change, "opening the breaker is logged")
	assert.Equal(t, "open", change["to"])
	assert.Equal(t, "system", change["from_ctx"], "a state change is logged with the base context")
	assert.Equal(t, "githubclient", change["component"])
	rejected := logs["circuit breaker rejected a call to github"]
	require.NotNil(t, rejected, "a rejected call is logged")
	assert.Equal(t, "req-77", rejected["from_ctx"], "the rejected call is logged with the context of the call")
}

func TestClient_circuitBreakerLogsWithoutBaseContext(t *testing.T) {
	logger, records := logRecords(t)
	f := newFake(t, status(500))
	c := f.clientWith(t, f.testConfig(""), githubclient.Deps{Logger: logger})

	for range 3 {
		require.ErrorIs(t, c.CheckRepository(context.Background(), "golang/go"), githubclient.ErrUnavailable)
	}

	change := records()["circuit breaker state changed"]
	require.NotNil(t, change)
	assert.NotContains(t, change, "from_ctx")
}

func TestClient_retryPauses(t *testing.T) {
	const backoff = 100 * time.Millisecond
	var (
		mu    sync.Mutex
		times []time.Time
	)
	f := newFake(t, func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		times = append(times, time.Now())
		mu.Unlock()
		w.WriteHeader(http.StatusBadGateway)
	})
	cfg := f.testConfig("")
	cfg.Backoff = backoff
	logger, records := logRecords(t)

	err := f.clientWith(t, cfg, githubclient.Deps{Logger: logger}).CheckRepository(context.Background(), "golang/go")

	require.ErrorIs(t, err, githubclient.ErrUnavailable)
	mu.Lock()
	defer mu.Unlock()
	require.Len(t, times, 3)
	first, second := times[1].Sub(times[0]), times[2].Sub(times[1])
	assert.GreaterOrEqual(t, first, backoff, "the first pause is the backoff")
	assert.Less(t, first, 3*backoff, "the first pause is not yet doubled")
	assert.GreaterOrEqual(t, second, 2*backoff, "the pause doubles before each further attempt")
	assert.InDelta(t, 3, records()["github attempt failed"]["attempt"], 0, "attempts are numbered from 1")
}
