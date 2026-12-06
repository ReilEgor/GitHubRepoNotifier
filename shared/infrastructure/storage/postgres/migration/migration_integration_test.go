//go:build integration

package migration_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/storage/postgres/migration"
	"github.com/ReilEgor/GitHubRepoNotifier/shared/infrastructure/storage/postgres/pgtest"
)

var server *pgtest.Server

func TestMain(m *testing.M) {
	srv, err := pgtest.Start(context.Background())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	server = srv
	code := m.Run()
	if err := srv.Stop(); err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	os.Exit(code)
}

func sqlFile(body string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(body)} }

// twoTables has migrations 1 and 2, each with its down file.
var twoTables = fstest.MapFS{
	"000001_items.up.sql":   sqlFile("CREATE TABLE items (id BIGSERIAL PRIMARY KEY);"),
	"000001_items.down.sql": sqlFile("DROP TABLE items;"),
	"000002_tags.up.sql":    sqlFile("CREATE TABLE tags (id BIGSERIAL PRIMARY KEY);"),
	"000002_tags.down.sql":  sqlFile("DROP TABLE tags;"),
}

func blocking(src fstest.MapFS) migration.Sequence {
	return migration.Sequence{Source: src, Table: migration.BlockingTable}
}

func newPool(t *testing.T, dsn string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}

func TestUp(t *testing.T) {
	ctx := context.Background()

	t.Run("success - applies every migration and a second run changes nothing", func(t *testing.T) {
		dsn := server.DSN(t)

		require.NoError(t, migration.Up(ctx, dsn, blocking(twoTables)))
		require.NoError(t, migration.Up(ctx, dsn, blocking(twoTables)))

		var version int64
		require.NoError(t, newPool(t, dsn).QueryRow(ctx, "SELECT version FROM schema_migrations").Scan(&version))
		assert.Equal(t, int64(2), version)
	})

	t.Run("success - a sequence records its versions in its own table", func(t *testing.T) {
		dsn := server.DSN(t)

		seq := migration.Sequence{Source: twoTables, Table: "schema_migrations_other"}
		require.NoError(t, migration.Up(ctx, dsn, seq))

		var version int64
		require.NoError(t, newPool(t, dsn).QueryRow(ctx, "SELECT version FROM schema_migrations_other").Scan(&version))
		assert.Equal(t, int64(2), version)
	})

	t.Run("success - a directory without migration files applies nothing", func(t *testing.T) {
		dsn := server.DSN(t)
		empty := fstest.MapFS{"background/README.md": sqlFile("rules")}

		require.NoError(t, migration.Up(ctx, dsn, migration.Sequence{
			Source: empty, Dir: "background", Table: migration.BackgroundTable,
		}))
	})

	t.Run("success - the background sequence in a subdirectory has its own version table", func(t *testing.T) {
		dsn := server.DSN(t)
		files := fstest.MapFS{
			"000001_items.up.sql":                    twoTables["000001_items.up.sql"],
			"background/000001_items_index.up.sql":   sqlFile("CREATE INDEX CONCURRENTLY idx_items_id ON items (id);"),
			"background/000001_items_index.down.sql": sqlFile("DROP INDEX CONCURRENTLY idx_items_id;"),
		}

		require.NoError(t, migration.Up(ctx, dsn, blocking(files)))
		require.NoError(t, migration.Up(ctx, dsn, migration.Sequence{
			Source: files, Dir: "background", Table: migration.BackgroundTable,
		}))

		var indexes int
		require.NoError(t, newPool(t, dsn).QueryRow(ctx,
			"SELECT count(*) FROM pg_indexes WHERE indexname = 'idx_items_id'").Scan(&indexes))
		assert.Equal(t, 1, indexes, "CREATE INDEX CONCURRENTLY runs outside a transaction")
	})

	t.Run("error - a broken migration fails", func(t *testing.T) {
		broken := fstest.MapFS{"000001_broken.up.sql": sqlFile("CREATE TABLE;")}

		require.Error(t, migration.Up(ctx, server.DSN(t), blocking(broken)))
	})

	t.Run("error - a migration that waits for a lock gives up after the lock timeout", func(t *testing.T) {
		dsn := server.DSN(t)
		require.NoError(t, migration.Up(ctx, dsn, blocking(twoTables)))
		pool := newPool(t, dsn)

		// A long transaction holds the table, like a slow query of the running version.
		tx, err := pool.Begin(ctx)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, tx.Rollback(ctx)) })
		_, err = tx.Exec(ctx, "LOCK TABLE items IN ACCESS EXCLUSIVE MODE")
		require.NoError(t, err)

		next := fstest.MapFS{
			"000001_items.up.sql":  twoTables["000001_items.up.sql"],
			"000002_tags.up.sql":   twoTables["000002_tags.up.sql"],
			"000003_column.up.sql": sqlFile("ALTER TABLE items ADD COLUMN name TEXT;"),
		}
		start := time.Now()
		err = migration.Up(ctx, dsn, blocking(next))

		require.ErrorContains(t, err, "lock timeout")
		assert.Less(t, time.Since(start), 2*migration.LockTimeout)
	})
}

func TestLatest(t *testing.T) {
	t.Run("success - the highest version", func(t *testing.T) {
		latest, err := migration.Latest(blocking(twoTables))

		require.NoError(t, err)
		assert.Equal(t, uint(2), latest)
	})

	t.Run("error - no migrations", func(t *testing.T) {
		_, err := migration.Latest(blocking(fstest.MapFS{}))

		require.Error(t, err)
	})
}

func TestBlockingApplied(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name    string
		source  fstest.MapFS
		upFails bool
		latest  uint
		wantErr bool
	}{
		{name: "success - database at the binary's version", source: twoTables, latest: 2},
		{name: "success - database ahead of the binary, the old copy of blue-green", source: twoTables, latest: 1},
		{name: "error - database behind the binary", source: twoTables, latest: 3, wantErr: true},
		{name: "error - nothing applied", latest: 1, wantErr: true},
		{
			name: "success - a newer migration failed half-way, the old copy keeps serving",
			source: fstest.MapFS{
				"000001_items.up.sql":  twoTables["000001_items.up.sql"],
				"000002_broken.up.sql": sqlFile("CREATE TABLE;"),
			},
			upFails: true,
			latest:  1,
		},
		{
			name:    "error - the binary's own migration failed half-way",
			source:  fstest.MapFS{"000001_broken.up.sql": sqlFile("CREATE TABLE;")},
			upFails: true,
			latest:  1,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn := server.DSN(t)
			if tt.source != nil {
				// The broken case fails on purpose and leaves the version dirty; the others must apply.
				upErr := migration.Up(ctx, dsn, blocking(tt.source))
				require.Equal(t, tt.upFails, upErr != nil, "migration.Up: %v", upErr)
			}

			err := migration.BlockingApplied(newPool(t, dsn), tt.latest)(ctx)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}
