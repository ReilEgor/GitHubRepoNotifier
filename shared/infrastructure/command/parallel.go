package command

import (
	"context"
	"errors"
)

// Parallel runs every fn on a shared context until the first of them returns, then cancels the context and waits for
// the rest. A service with several servers (HTTP, gRPC, the profiler) stops as a whole: one that fails takes the
// others down instead of leaving a half-working process. The result joins the errors of all of them.
func Parallel(ctx context.Context, fns ...func(ctx context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	errCh := make(chan error, len(fns))
	for _, fn := range fns {
		go func() { errCh <- fn(ctx) }()
	}

	errs := make([]error, 0, len(fns))
	for range fns {
		errs = append(errs, <-errCh)
		cancel()
	}
	return errors.Join(errs...)
}
