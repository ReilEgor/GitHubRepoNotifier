package pprof

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandler(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantBody   string
	}{
		{
			name:       "success - index lists the profiles",
			path:       "/debug/pprof/",
			wantStatus: http.StatusOK,
			wantBody:   "heap",
		},
		{name: "success - heap profile in text", path: "/debug/pprof/heap?debug=1", wantStatus: http.StatusOK},
		{
			name:       "success - goroutine profile in text",
			path:       "/debug/pprof/goroutine?debug=1",
			wantStatus: http.StatusOK,
		},
		{name: "success - block profile in text", path: "/debug/pprof/block?debug=1", wantStatus: http.StatusOK},
		{name: "error - unknown profile", path: "/debug/pprof/nothing", wantStatus: http.StatusNotFound},
		{name: "error - nothing outside /debug", path: "/", wantStatus: http.StatusNotFound},
	}
	h := Handler(nil)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.path, nil))

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.Contains(t, rec.Body.String(), tt.wantBody)
		})
	}
}

func TestHandler_Vars(t *testing.T) {
	h := Handler(Vars{"pool": func() any { return map[string]int{"acquired_conns": 3} }})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/debug/vars", nil))

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	var body struct {
		Goroutines int            `json:"goroutines"`
		Pool       map[string]int `json:"pool"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Positive(t, body.Goroutines)
	assert.Equal(t, map[string]int{"acquired_conns": 3}, body.Pool)
}

func TestRun(t *testing.T) {
	t.Cleanup(func() {
		runtime.SetBlockProfileRate(0)
		runtime.SetMutexProfileFraction(0)
	})

	t.Run("success - without an address nothing starts until the context ends", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- Run(ctx, "", nil) }()

		select {
		case err := <-done:
			t.Fatalf("Run returned before the context ended: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
		assert.Equal(t, 0, runtime.SetMutexProfileFraction(-1), "mutex sampling stays off")

		cancel()
		require.NoError(t, <-done)
	})

	t.Run("success - with an address the profiler answers and stops with the context", func(t *testing.T) {
		addr := freeAddr(t)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() { done <- Run(ctx, addr, nil) }()

		require.Eventually(t, func() bool {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/debug/pprof/", nil)
			if err != nil {
				return false
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return false
			}
			defer func() { assert.NoError(t, resp.Body.Close()) }()
			return resp.StatusCode == http.StatusOK
		}, 5*time.Second, 20*time.Millisecond)
		assert.Equal(t, mutexProfileFraction, runtime.SetMutexProfileFraction(-1), "mutex sampling is on")

		cancel()
		require.NoError(t, <-done)
	})
}

// freeAddr returns a local address no one listens on.
func freeAddr(t *testing.T) string {
	t.Helper()
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	return addr
}
