package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"

	"github.com/ReilEgor/GitHubRepoNotifier/shared/buildinfo"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/pprof"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/probe"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/storage/postgres/migration"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	sharedPostgres "github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/storage/postgres"

	"github.com/ReilEgor/GitHubRepoNotifier/services/subscription/internal/infrastructure/adapter"
	"github.com/ReilEgor/GitHubRepoNotifier/services/subscription/internal/infrastructure/ratelimit"
	httptransport "github.com/ReilEgor/GitHubRepoNotifier/services/subscription/internal/transport/http"
	"github.com/ReilEgor/GitHubRepoNotifier/services/subscription/internal/transport/http/middleware"
	"github.com/ReilEgor/GitHubRepoNotifier/services/subscription/migrations"
	"github.com/ReilEgor/GitHubRepoNotifier/services/subscription/static"
)

// App is the assembled service.
type App struct {
	Handler http.Handler
	// Vars are what the profiler reports on /debug/vars.
	Vars pprof.Vars
}

func newApp(router *gin.Engine, pool *pgxpool.Pool) *App {
	return &App{Handler: router, Vars: pprof.Vars{"postgres_pool": sharedPostgres.PoolStats(pool)}}
}

func provideTrackingConn(cfg Config) (*grpc.ClientConn, func(), error) {
	conn, err := grpc.NewClient(cfg.TrackingGRPCAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, nil, fmt.Errorf("dial tracking: %w", err)
	}
	return conn, func() {
		if err := conn.Close(); err != nil {
			slog.Warn("close tracking connection", slog.String("error", err.Error()))
		}
	}, nil
}

func provideTrackingClient(conn *grpc.ClientConn, cfg Config) *adapter.TrackingClient {
	return adapter.NewTrackingClient(conn, cfg.APIKey)
}

// providePool opens the connection pool and checks the database; a service whose database is down does not start.
func providePool(ctx context.Context, cfg Config) (*pgxpool.Pool, func(), error) {
	pool, err := sharedPostgres.NewPool(ctx, cfg.DBURL, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("open database: %w", err)
	}
	return pool, pool.Close, nil
}

// provideRedis returns the client of the Redis that keeps the rate limit counters.
func provideRedis(cfg Config) (*redis.Client, func()) {
	client := ratelimit.NewClient(net.JoinHostPort(cfg.RedisHost, cfg.RedisPort), cfg.RedisPassword)
	return client, func() {
		if err := client.Close(); err != nil {
			slog.Warn("close redis client", slog.String("error", err.Error()))
		}
	}
}

// provideLimiter returns the limiter that counts requests in Redis.
func provideLimiter(cfg Config, client *redis.Client) (middleware.Limiter, error) {
	limit, window, err := ratelimit.ParseRate(cfg.RateLimit)
	if err != nil {
		return nil, fmt.Errorf("rate limit: %w", err)
	}
	return ratelimit.NewRedis(client, limit, window), nil
}

// provideProbe returns the service endpoints. The service is ready when the database has its blocking migrations and
// both PostgreSQL and Redis answer; tracking is not checked, it is a separate deployment behind Traefik.
func provideProbe(pool *pgxpool.Pool, client *redis.Client) (http.Handler, error) {
	latest, err := migration.Latest(migrations.Blocking)
	if err != nil {
		return nil, fmt.Errorf("read built-in migrations: %w", err)
	}
	return probe.NewHandler(buildinfo.Commit,
		probe.Check{Name: "migrations", Run: migration.BlockingApplied(pool, latest)},
		probe.Check{Name: "postgres", Run: pool.Ping},
		probe.Check{Name: "redis", Run: func(ctx context.Context) error {
			if err := client.Ping(ctx).Err(); err != nil {
				return fmt.Errorf("ping redis: %w", err)
			}
			return nil
		}},
	), nil
}

func provideRouter(
	h *httptransport.Handler, limiter middleware.Limiter, cfg Config, probeHandler http.Handler,
) (*gin.Engine, error) {
	engine, err := httptransport.NewRouter(
		h,
		limiter,
		cfg.APIKey,
		cfg.TrustedProxies,
		probeHandler,
		static.Files,
	)
	if err != nil {
		return nil, fmt.Errorf("build router: %w", err)
	}
	return engine, nil
}
