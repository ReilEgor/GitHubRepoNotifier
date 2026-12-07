// Command subscription runs the subscription service.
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
	"github.com/ReilEgor/GitHubRepoNotifier/shared/ctxlog"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/command"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/httpserver"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/pprof"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/probe"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/storage/postgres/migration"
	"github.com/caarlos0/env/v11"

	"github.com/ReilEgor/GitHubRepoNotifier/services/subscription/migrations"
)

func main() {
	jsonHandler := slog.NewJSONHandler(os.Stdout, nil)
	logger := slog.New(ctxlog.NewHandler(jsonHandler)).With(slog.String("service", "subscription"))
	slog.SetDefault(logger)

	if err := run(os.Args[1:]); err != nil {
		logger.Error("service stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := command.Run(ctx, args, command.Service{
		Migrate:           func(ctx context.Context) error { return migrate(ctx, migrations.Blocking) },
		MigrateBackground: func(ctx context.Context) error { return migrate(ctx, migrations.Background) },
		Serve:             serve,
		ReadyURL:          "http://127.0.0.1:" + config.Env("APP_HTTP_PORT", defaultHTTPPort) + "/readyz",
		Ready:             probe.Ready,
	}); err != nil {
		return fmt.Errorf("%s: %w", command.Name(args), err)
	}
	return nil
}

// migrate applies one sequence of the migrations built into the binary; it needs DB_URL only.
func migrate(ctx context.Context, seq migration.Sequence) error {
	cfg, err := env.ParseAs[DBConfig]()
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	if err := migration.Up(ctx, cfg.DBURL, seq); err != nil {
		return fmt.Errorf("apply %s: %w", seq.Table, err)
	}
	return nil
}

// serve runs the HTTP server and the profiler, if enabled, until ctx is canceled or one of them fails.
func serve(ctx context.Context) error {
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}

	app, cleanup, err := initApp(ctx, cfg)
	if err != nil {
		return fmt.Errorf("assemble service: %w", err)
	}
	defer cleanup()

	addr := ":" + cfg.HTTPPort
	slog.InfoContext(ctx, "http server starting",
		slog.String("addr", addr),
		slog.String("version", buildinfo.Commit),
	)

	err = command.Parallel(ctx,
		func(ctx context.Context) error { return httpserver.Run(ctx, addr, app.Handler) },
		func(ctx context.Context) error { return pprof.Run(ctx, cfg.PprofAddr, app.Vars) },
	)
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}
