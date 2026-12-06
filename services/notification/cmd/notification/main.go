// Command notification runs the notification service.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/ReilEgor/GitHubRepoNotifier/shared/buildinfo"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/config"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/command"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/httpserver"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/probe"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With(slog.String("service", "notification"))
	slog.SetDefault(logger)

	if err := run(os.Args[1:]); err != nil {
		logger.Error("service stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

// run dispatches the subcommand. notification has no database yet, so run is the same as serve and migrate is an error.
func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	port := config.Env("SENDER_HEALTH_PORT", "8082")
	if err := command.Run(ctx, args, command.Service{
		Serve:    func(ctx context.Context) error { return serve(ctx, port) },
		ReadyURL: "http://127.0.0.1:" + port + "/readyz",
		Ready:    probe.Ready,
	}); err != nil {
		return fmt.Errorf("%s: %w", command.Name(args), err)
	}
	return nil
}

// serve runs the HTTP service endpoints until ctx is canceled.
func serve(ctx context.Context, port string) error {
	addr := ":" + port
	slog.InfoContext(ctx, "http server starting",
		slog.String("addr", addr),
		slog.String("version", buildinfo.Commit),
	)

	if err := httpserver.Run(ctx, addr, probe.NewHandler(buildinfo.Commit)); err != nil {
		return fmt.Errorf("run http server: %w", err)
	}
	return nil
}
