// Package migration applies the schema migrations built into a service binary (ADR-0013) and tells whether the
// database has every blocking migration the binary expects.
package migration

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"

	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5" // registers the pgx5 database driver.
)

// LockTimeout bounds how long a blocking migration waits for a lock held by running queries; a migration that would
// wait longer fails instead of stalling every query queued behind it.
const LockTimeout = 5 * time.Second

// BlockingTable is the version table of the blocking migrations, the one golang-migrate uses by default; the
// migrate/migrate container of the local Compose file and the integration tests write to it too.
const BlockingTable = "schema_migrations"

const appliedBlockingQuery = "SELECT version, dirty FROM schema_migrations"

// Sequence is one ordered set of migrations and the table that records which of them are applied.
type Sequence struct {
	Source fs.FS
	Table  string
}

// Up applies every migration of seq that the database at dsn has not applied yet.
func Up(ctx context.Context, dsn string, seq Sequence) error {
	const op = "migration.Up"

	m, err := newMigrate(dsn, seq)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer func() {
		srcErr, dbErr := m.Close()
		if closeErr := errors.Join(srcErr, dbErr); closeErr != nil {
			slog.WarnContext(ctx, "close migrator", slog.String("op", op), slog.String("error", closeErr.Error()))
		}
	}()

	err = m.Up()
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("%s: apply %s: %w", op, seq.Table, err)
	}
	version, _, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return fmt.Errorf("%s: read version of %s: %w", op, seq.Table, err)
	}
	slog.InfoContext(ctx, "migrations applied",
		slog.String("op", op), slog.String("table", seq.Table), slog.Uint64("version", uint64(version)))
	return nil
}

// newMigrate opens a migrator on dsn whose session waits for locks at most LockTimeout. pgx passes a connection
// parameter it does not know to the server as a session setting, so lock_timeout applies to every statement.
func newMigrate(dsn string, seq Sequence) (*migrate.Migrate, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	u.Scheme = "pgx5"
	q := u.Query()
	q.Set("x-migrations-table", seq.Table)
	q.Set("lock_timeout", LockTimeout.String())
	u.RawQuery = q.Encode()

	src, err := iofs.New(seq.Source, ".")
	if err != nil {
		return nil, fmt.Errorf("open migrations of %s: %w", seq.Table, err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", src, u.String())
	if err != nil {
		return nil, fmt.Errorf("create migrator: %w", err)
	}
	return m, nil
}

// Latest returns the highest version among the migrations of src.
func Latest(src fs.FS) (uint, error) {
	const op = "migration.Latest"

	s, err := iofs.New(src, ".")
	if err != nil {
		return 0, fmt.Errorf("%s: open migrations: %w", op, err)
	}
	defer func() {
		if closeErr := s.Close(); closeErr != nil {
			slog.Warn("close migration source", slog.String("op", op), slog.String("error", closeErr.Error()))
		}
	}()

	version, err := s.First()
	if err != nil {
		return 0, fmt.Errorf("%s: first migration: %w", op, err)
	}
	for {
		next, err := s.Next(version)
		if errors.Is(err, os.ErrNotExist) {
			return version, nil
		}
		if err != nil {
			return 0, fmt.Errorf("%s: migration after %d: %w", op, version, err)
		}
		version = next
	}
}

// BlockingApplied returns a readiness check: it passes when the database has applied, cleanly, the blocking migration
// latest or a newer one. A newer one is fine: during a blue-green switch the old copy keeps serving after the new copy
// has migrated, and the expand/contract rule (ADR-0014) keeps the schema compatible with it.
func BlockingApplied(pool *pgxpool.Pool, latest uint) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		const op = "migration.BlockingApplied"

		var (
			version int64
			dirty   bool
		)
		if err := pool.QueryRow(ctx, appliedBlockingQuery).Scan(&version, &dirty); err != nil {
			return fmt.Errorf("%s: read version: %w", op, err)
		}
		if dirty {
			return fmt.Errorf("%s: migration %d failed half-way", op, version)
		}
		if version < int64(latest) {
			return fmt.Errorf("%s: database is at %d, the binary needs %d", op, version, latest)
		}
		return nil
	}
}
