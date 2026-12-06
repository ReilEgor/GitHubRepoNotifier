// Package probe serves the service endpoints that report liveness, readiness and the running build, and asks a
// service for its readiness from inside its container.
package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

// checkTimeout bounds one readiness check, so a hung dependency makes the service not ready instead of hanging the
// probe. Docker and Traefik wait longer than this for an answer.
const checkTimeout = 2 * time.Second

// Check is one dependency the service needs before it can take requests.
type Check struct {
	// Name appears in the /readyz body; the error itself goes only to the log, since /readyz may be public.
	Name string
	Run  func(ctx context.Context) error
}

// NewHandler returns a handler that serves GET /health, GET /readyz and GET /version.
// The version argument is the git commit the binary was built from. /readyz answers 200 only when every check passes;
// with no checks it is the same as /health.
func NewHandler(version string, checks ...Check) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, r, http.StatusOK, map[string]any{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		failed := runChecks(r.Context(), checks)
		if len(failed) > 0 {
			writeJSON(w, r, http.StatusServiceUnavailable, map[string]any{"status": "not ready", "failed": failed})
			return
		}
		writeJSON(w, r, http.StatusOK, map[string]any{"status": "ready"})
	})
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, r, http.StatusOK, map[string]any{"version": version})
	})
	return mux
}

// runChecks runs every check and returns the names of those that failed.
func runChecks(ctx context.Context, checks []Check) []string {
	failed := []string{}
	for _, c := range checks {
		checkCtx, cancel := context.WithTimeout(ctx, checkTimeout)
		err := c.Run(checkCtx)
		cancel()
		if err != nil {
			slog.WarnContext(ctx, "not ready",
				slog.String("component", "probe"), slog.String("check", c.Name), slog.String("error", err.Error()))
			failed = append(failed, c.Name)
		}
	}
	return failed
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.ErrorContext(r.Context(), "write response", slog.String("error", err.Error()))
	}
}

// Ready asks url (a /readyz endpoint) and fails unless it answers 200. The image's HEALTHCHECK runs it through the
// healthcheck subcommand: the image has no shell and no curl.
func Ready(ctx context.Context, url string) error {
	const op = "probe.Ready"

	ctx, cancel := context.WithTimeout(ctx, checkTimeout+time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("%s: build request: %w", op, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			slog.WarnContext(ctx, "close response body", slog.String("op", op), slog.String("error", err.Error()))
		}
	}()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s answered %d", op, url, resp.StatusCode)
	}
	return nil
}
