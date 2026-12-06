// Package pprof serves the profiler of a service on a separate internal address (ADR-0018). The endpoints reveal the
// internals of the process and can load it themselves, so they never share a router with the public API, and without
// an address nothing starts at all.
package pprof

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/pprof"
	"runtime"
	"time"

	"github.com/felixge/fgprof"
)

const (
	// blockProfileRate samples, on average, one blocking event per this many nanoseconds spent blocked: waits of
	// about 10 µs and longer show up, while the cost of sampling every channel operation is avoided.
	blockProfileRate = 10_000
	// mutexProfileFraction reports one in this many mutex contention events.
	mutexProfileFraction = 100

	readHeaderTimeout = 5 * time.Second
	shutdownTimeout   = 5 * time.Second
)

// Vars are the values /debug/vars reports, by name; each function is called on every request.
type Vars map[string]func() any

// Handler returns the profiler endpoints on their own mux:
//
//	/debug/pprof/          the runtime profiles: profile (CPU), heap, goroutine, block, mutex, allocs, trace
//	/debug/fgprof          the wall-clock profile: on-CPU and off-CPU time, including waits for the network and locks
//	/debug/vars            JSON with the number of goroutines and every entry of vars
func Handler(vars Vars) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	mux.Handle("/debug/fgprof", fgprof.Handler())
	mux.Handle("/debug/vars", varsHandler(vars))
	return mux
}

// Run serves the profiler on addr until ctx is canceled. With an empty addr it creates no server, leaves block and
// mutex sampling off and only waits for ctx, so the caller runs it next to its other servers either way.
func Run(ctx context.Context, addr string, vars Vars) error {
	const op = "pprof.Run"

	if addr == "" {
		<-ctx.Done()
		return nil
	}
	runtime.SetBlockProfileRate(blockProfileRate)
	runtime.SetMutexProfileFraction(mutexProfileFraction)

	// No write timeout: a CPU or wall-clock profile streams for as many seconds as it was asked for.
	srv := &http.Server{Addr: addr, Handler: Handler(vars), ReadHeaderTimeout: readHeaderTimeout}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	slog.InfoContext(ctx, "profiler starting", slog.String("op", op), slog.String("addr", addr))

	select {
	case err := <-errCh:
		return fmt.Errorf("%s: listen: %w", op, err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("%s: shutdown: %w", op, err)
	}
	if err := <-errCh; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("%s: serve: %w", op, err)
	}
	return nil
}

func varsHandler(vars Vars) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body := make(map[string]any, len(vars)+1)
		body["goroutines"] = runtime.NumGoroutine()
		for name, value := range vars {
			body[name] = value()
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(body); err != nil {
			slog.WarnContext(r.Context(), "write debug vars",
				slog.String("op", "pprof.varsHandler"), slog.String("error", err.Error()))
		}
	}
}
