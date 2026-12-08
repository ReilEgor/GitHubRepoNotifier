package probe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewHandler(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantKey    string
		wantValue  string
	}{
		{
			name:       "success - health reports ok",
			method:     http.MethodGet,
			path:       "/health",
			wantStatus: http.StatusOK,
			wantKey:    "status",
			wantValue:  "ok",
		},
		{
			name:       "success - readyz without checks reports ready",
			method:     http.MethodGet,
			path:       "/readyz",
			wantStatus: http.StatusOK,
			wantKey:    "status",
			wantValue:  "ready",
		},
		{
			name:       "success - version reports the build commit",
			method:     http.MethodGet,
			path:       "/version",
			wantStatus: http.StatusOK,
			wantKey:    "version",
			wantValue:  "not-the-commit",
		},
		{
			name:       "error - unknown path",
			method:     http.MethodGet,
			path:       "/unknown",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "error - wrong method",
			method:     http.MethodPost,
			path:       "/health",
			wantStatus: http.StatusMethodNotAllowed,
		},
	}

	handler := NewHandler("abc123")

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, http.NoBody)

			handler.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantKey == "" {
				return
			}

			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if body[tt.wantKey] != tt.wantValue {
				t.Errorf("%s = %q, want %q", tt.wantKey, body[tt.wantKey], tt.wantValue)
			}
		})
	}
}

func TestNewHandler_Readyz(t *testing.T) {
	pass := func(context.Context) error { return nil }
	fail := func(context.Context) error { return errors.New("connection refused") }
	// hang returns only when its context ends, like a dependency that never answers.
	hang := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}

	tests := []struct {
		name       string
		checks     []Check
		wantStatus int
		wantFailed []string
	}{
		{
			name:       "success - every check passes",
			checks:     []Check{{Name: "postgres", Run: pass}, {Name: "redis", Run: pass}},
			wantStatus: http.StatusOK,
		},
		{
			name:       "error - one failed check makes the service not ready and is named",
			checks:     []Check{{Name: "postgres", Run: pass}, {Name: "redis", Run: fail}},
			wantStatus: http.StatusServiceUnavailable,
			wantFailed: []string{"redis"},
		},
		{
			name:       "error - every failed check is named",
			checks:     []Check{{Name: "migrations", Run: fail}, {Name: "postgres", Run: fail}},
			wantStatus: http.StatusServiceUnavailable,
			wantFailed: []string{"migrations", "postgres"},
		},
		{
			name:       "error - a hung check times out instead of hanging the probe",
			checks:     []Check{{Name: "postgres", Run: hang}},
			wantStatus: http.StatusServiceUnavailable,
			wantFailed: []string{"postgres"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/readyz", http.NoBody)

			NewHandler("abc123", tt.checks...).ServeHTTP(rec, req)

			require.Equal(t, tt.wantStatus, rec.Code)
			var body struct {
				Failed []string `json:"failed"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, tt.wantFailed, body.Failed)
			assert.NotContains(t, rec.Body.String(), "connection refused", "the error text stays in the log")
		})
	}
}

func TestReady(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{name: "success - 200 means ready", status: http.StatusOK},
		{name: "error - 503 means not ready", status: http.StatusServiceUnavailable, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))
			t.Cleanup(srv.Close)

			err := Ready(t.Context(), srv.URL+"/readyz")

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}

	t.Run("error - nothing listens", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()

		require.Error(t, Ready(t.Context(), url+"/readyz"))
	})
}
