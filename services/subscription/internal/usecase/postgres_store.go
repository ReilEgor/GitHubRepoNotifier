package usecase

import (
	"github.com/ReilEgor/GitHubRepoNotifier/services/subscription/internal/domain/repository"
	"github.com/ReilEgor/GitHubRepoNotifier/services/subscription/internal/repository/postgres"
)

// The use case layer names the PostgreSQL implementation directly instead of the repository interface.
var _ repository.UserRepository = (*postgres.UserRepository)(nil)
