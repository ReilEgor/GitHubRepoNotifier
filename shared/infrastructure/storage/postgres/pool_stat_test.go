package postgres

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPoolStats(t *testing.T) {
	// The pool connects lazily, so a pool that has never been used needs no database.
	pool, err := pgxpool.New(t.Context(), "postgres://user:password@127.0.0.1:1/db?pool_max_conns=7")
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	stat, ok := PoolStats(pool)().(PoolStat)

	require.True(t, ok)
	assert.Equal(t, PoolStat{MaxConns: 7}, stat)
}
