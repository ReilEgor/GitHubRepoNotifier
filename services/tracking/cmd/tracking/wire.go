//go:build wireinject

package main

import (
	"context"

	"github.com/ReilEgor/GitHubRepoNotifier/libs/githubclient"
	"github.com/google/wire"

	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/domain/repository"
	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/domain/service"
	domainusecase "github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/domain/usecase"
	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/infrastructure/cache"
	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/infrastructure/clients/github"
	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/repository/postgres"
	trackinggrpc "github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/transport/grpc"
	"github.com/ReilEgor/GitHubRepoNotifier/services/tracking/internal/usecase"
)

// repositorySet provides the repositories. Replacing it switches the storage.
var repositorySet = wire.NewSet(
	providePool,
	postgres.NewRepositoryRepository,
	wire.Bind(new(repository.RepositoryRepository), new(*postgres.RepositoryRepository)),
)

// githubSet provides the GitHub client: the libs/githubclient library with the Redis cache and the HTTP transport of
// tracking, behind the adapter that speaks the domain errors. Replacing it switches between GitHub and the static list.
var githubSet = wire.NewSet(
	provideRedis,
	cache.NewRedisCache,
	wire.Bind(new(githubclient.Cache), new(*cache.RedisCache)),
	provideGitHubDoer,
	provideGitHubLibrary,
	github.NewClient,
	wire.Bind(new(service.GitHubClient), new(*github.Client)),
)

func initApp(ctx context.Context, cfg Config) (*App, func(), error) {
	wire.Build(
		repositorySet,
		githubSet,
		usecase.NewRepositoryUseCase,
		wire.Bind(new(domainusecase.RepositoryUseCase), new(*usecase.RepositoryUseCase)),
		trackinggrpc.NewServer,
		provideGRPCServer,
		provideProbe,
		newApp,
	)
	return nil, nil, nil
}
