// Package command dispatches the subcommands every service binary has. The image has no shell, so everything done
// around the server — migrations, the health check — is a subcommand of the same binary (docs/spec/delivery.md).
package command

import (
	"context"
	"errors"
	"fmt"
)

// ErrUsage means the arguments name no known subcommand.
var ErrUsage = errors.New("usage: <service> [run|migrate|serve|healthcheck]")

// Service is what one service does for each subcommand.
type Service struct {
	// Migrate applies the blocking migrations; nil for a service without a database.
	Migrate func(ctx context.Context) error
	// Serve runs the server until ctx is canceled.
	Serve func(ctx context.Context) error
	// ReadyURL is the service's own /readyz, asked by healthcheck.
	ReadyURL string
	// Ready asks ReadyURL; probe.Ready in production.
	Ready func(ctx context.Context, url string) error
}

// Run runs the subcommand named by args[0]; with no arguments it runs "run".
//
//	run          blocking migrations, then the server: the default command of the image
//	migrate      blocking migrations only
//	serve        the server only
//	healthcheck  exits non-zero unless the running server answers /readyz with 200
func Run(ctx context.Context, args []string, s Service) error {
	name := Name(args)
	if len(args) > 1 {
		return fmt.Errorf("%w: %s takes no arguments", ErrUsage, name)
	}

	switch name {
	case "run":
		if err := migrate(ctx, s); err != nil {
			return err
		}
		return s.Serve(ctx)
	case "migrate":
		if s.Migrate == nil {
			return fmt.Errorf("%w: this service has no database to migrate", ErrUsage)
		}
		return migrate(ctx, s)
	case "serve":
		return s.Serve(ctx)
	case "healthcheck":
		return s.Ready(ctx, s.ReadyURL)
	default:
		return fmt.Errorf("%w: unknown command %q", ErrUsage, name)
	}
}

// Name returns the subcommand args names: the first argument, or run when there is none.
func Name(args []string) string {
	if len(args) == 0 {
		return "run"
	}
	return args[0]
}

func migrate(ctx context.Context, s Service) error {
	if s.Migrate == nil {
		return nil
	}
	if err := s.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
