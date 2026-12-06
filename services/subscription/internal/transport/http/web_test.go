package http_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	httptransport "github.com/ReilEgor/GitHubRepoNotifier/services/subscription/internal/transport/http"
)

// denyAll is a rate limiter that refuses every request.
type denyAll struct{}

func (denyAll) Allow(context.Context, string) (bool, error) { return false, nil }

var webFiles = fstest.MapFS{
	"index.html":  {Data: []byte("<!doctype html><title>page</title>")},
	"styles.css":  {Data: []byte("body{}")},
	"app.js":      {Data: []byte("console.log(1)")},
	"favicon.svg": {Data: []byte("<svg/>")},
	"notes.txt":   {Data: []byte("not served")},
}

func webRouter(t *testing.T) http.Handler {
	t.Helper()
	router, err := httptransport.NewRouter(nil, denyAll{}, apiKey, nil, http.NotFoundHandler(), webFiles)
	require.NoError(t, err)
	return router
}

func get(t *testing.T, h http.Handler, path string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody)
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNewRouter_webPage(t *testing.T) {
	tests := []struct {
		name            string
		path            string
		wantStatus      int
		wantContentType string
		wantBody        string
	}{
		{
			name:            "success - page on the root, past a rate limiter that refuses everything",
			path:            "/",
			wantStatus:      http.StatusOK,
			wantContentType: "text/html; charset=utf-8",
			wantBody:        "<title>page</title>",
		},
		{
			name:            "success - script",
			path:            "/static/app.js",
			wantStatus:      http.StatusOK,
			wantContentType: "text/javascript; charset=utf-8",
			wantBody:        "console.log(1)",
		},
		{
			name:            "success - styles",
			path:            "/static/styles.css",
			wantStatus:      http.StatusOK,
			wantContentType: "text/css; charset=utf-8",
		},
		{
			name:            "success - icon",
			path:            "/static/favicon.svg",
			wantStatus:      http.StatusOK,
			wantContentType: "image/svg+xml",
		},
		{name: "error - unknown file", path: "/static/missing.js", wantStatus: http.StatusNotFound},
		{name: "error - file of an unknown type", path: "/static/notes.txt", wantStatus: http.StatusNotFound},
		{name: "error - page is served only on the root", path: "/static/index.html", wantStatus: http.StatusNotFound},
		{name: "error - nested path", path: "/static/x/app.js", wantStatus: http.StatusNotFound},
		{name: "error - profiler is not on the public router", path: "/debug/pprof/", wantStatus: http.StatusNotFound},
	}
	router := webRouter(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := get(t, router, tt.path, nil)

			require.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantStatus != http.StatusOK {
				return
			}
			assert.Equal(t, tt.wantContentType, rec.Header().Get("Content-Type"))
			assert.Contains(t, rec.Body.String(), tt.wantBody)
			assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
			assert.Contains(t, rec.Header().Get("Content-Security-Policy"), "default-src 'self'")
			assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
			assert.NotEmpty(t, rec.Header().Get("ETag"))
		})
	}
}

func TestNewRouter_webPageETag(t *testing.T) {
	router := webRouter(t)
	first := get(t, router, "/static/app.js", nil)
	etag := first.Header().Get("ETag")
	require.NotEmpty(t, etag)

	t.Run("success - unchanged file answers 304 without a body", func(t *testing.T) {
		rec := get(t, router, "/static/app.js", http.Header{"If-None-Match": {etag}})

		assert.Equal(t, http.StatusNotModified, rec.Code)
		assert.Empty(t, rec.Body.String())
	})

	t.Run("success - stale tag gets the file", func(t *testing.T) {
		rec := get(t, router, "/static/app.js", http.Header{"If-None-Match": {`"stale"`}})

		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("success - every file has its own tag", func(t *testing.T) {
		assert.NotEqual(t, etag, get(t, router, "/static/styles.css", nil).Header().Get("ETag"))
	})
}

func TestNewRouter_webPageWithoutIndex(t *testing.T) {
	_, err := httptransport.NewRouter(nil, denyAll{}, apiKey, nil, http.NotFoundHandler(), fstest.MapFS{
		"app.js": {Data: []byte("")},
	})

	require.ErrorContains(t, err, "index.html")
}
