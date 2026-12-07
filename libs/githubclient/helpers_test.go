package githubclient_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ReilEgor/GitHubRepoNotifier/libs/githubclient"
)

// fakeGitHub answers every request with the scripted handler and counts the requests it received.
type fakeGitHub struct {
	srv   *httptest.Server
	calls atomic.Int64
}

func newFake(t *testing.T, handler http.HandlerFunc) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		handler(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// testConfig is fast: short timeout and backoff, three attempts.
func (f *fakeGitHub) testConfig(token string) githubclient.Config {
	return githubclient.Config{
		BaseURL:  f.srv.URL,
		Token:    token,
		Timeout:  100 * time.Millisecond,
		Attempts: 3,
		Backoff:  time.Millisecond,
	}
}

// client returns a client of the fake without a cache.
func (f *fakeGitHub) client(t *testing.T, token string) *githubclient.Client {
	t.Helper()
	return f.clientWith(t, f.testConfig(token), githubclient.Deps{})
}

// clientWith fills the missing Doer and Logger of deps and returns the client.
func (f *fakeGitHub) clientWith(t *testing.T, cfg githubclient.Config, deps githubclient.Deps) *githubclient.Client {
	t.Helper()
	if deps.Doer == nil {
		deps.Doer = f.srv.Client()
	}
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.DiscardHandler)
	}
	c, err := githubclient.New(cfg, deps)
	require.NoError(t, err)
	return c
}

func body(s string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if _, err := io.WriteString(w, s); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

// memCache is a Cache in memory that records the TTL of every write. With failing set, every call fails.
type memCache struct {
	mu      sync.Mutex
	values  map[string]string
	ttls    map[string]time.Duration
	failing bool
}

func newMemCache() *memCache {
	return &memCache{values: map[string]string{}, ttls: map[string]time.Duration{}}
}

var errCacheDown = errors.New("cache is down")

func (m *memCache) Get(_ context.Context, key string) (string, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failing {
		return "", false, errCacheDown
	}
	v, ok := m.values[key]
	return v, ok, nil
}

func (m *memCache) Set(_ context.Context, key, value string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failing {
		return errCacheDown
	}
	m.values[key], m.ttls[key] = value, ttl
	return nil
}

// expire forgets a key, as a cache does when its TTL passes.
func (m *memCache) expire(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.values, key)
}

func (m *memCache) ttl(key string) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ttls[key]
}

// ctxKey carries a value that the test handler copies into every record, as a service handler adds request_id.
type ctxKey struct{}

type ctxHandler struct{ slog.Handler }

func (h ctxHandler) Handle(ctx context.Context, r slog.Record) error {
	if v, ok := ctx.Value(ctxKey{}).(string); ok {
		r.AddAttrs(slog.String("from_ctx", v))
	}
	return h.Handler.Handle(ctx, r) //nolint:wrapcheck // the test handler only decorates the JSON handler.
}

func (h ctxHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return ctxHandler{h.Handler.WithAttrs(attrs)}
}

func (h ctxHandler) WithGroup(name string) slog.Handler { return ctxHandler{h.Handler.WithGroup(name)} }

// logRecords returns a logger that writes JSON with the ctxKey value and a function that reads the records by message.
func logRecords(t *testing.T) (*slog.Logger, func() map[string]map[string]any) {
	t.Helper()
	var (
		mu  sync.Mutex
		buf bytes.Buffer
	)
	logger := slog.New(ctxHandler{slog.NewJSONHandler(lockedWriter{&mu, &buf}, nil)})
	return logger, func() map[string]map[string]any {
		mu.Lock()
		defer mu.Unlock()
		records := map[string]map[string]any{}
		for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte{'\n'}) {
			var rec map[string]any
			require.NoError(t, json.Unmarshal(line, &rec))
			msg, ok := rec["msg"].(string)
			require.True(t, ok)
			records[msg] = rec
		}
		return records
	}
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p) //nolint:wrapcheck // bytes.Buffer.Write never fails.
}
