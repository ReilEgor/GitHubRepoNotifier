package postgres

import (
	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolStat is the state of a connection pool as the profiler reports it on /debug/vars (ADR-0018). The acquire numbers
// tell a query that waits for the database from one that waits for a free connection: a growing empty_acquire_count
// and empty_acquire_wait_ms mean requests queue for the pool.
type PoolStat struct {
	MaxConns             int32   `json:"max_conns"`
	TotalConns           int32   `json:"total_conns"`
	AcquiredConns        int32   `json:"acquired_conns"`
	IdleConns            int32   `json:"idle_conns"`
	AcquireCount         int64   `json:"acquire_count"`
	AcquireMs            float64 `json:"acquire_ms"`
	EmptyAcquireCount    int64   `json:"empty_acquire_count"`
	EmptyAcquireWaitMs   float64 `json:"empty_acquire_wait_ms"`
	CanceledAcquireCount int64   `json:"canceled_acquire_count"`
}

// PoolStats returns a function that reads the current state of pool.
func PoolStats(pool *pgxpool.Pool) func() any {
	return func() any {
		s := pool.Stat()
		return PoolStat{
			MaxConns:             s.MaxConns(),
			TotalConns:           s.TotalConns(),
			AcquiredConns:        s.AcquiredConns(),
			IdleConns:            s.IdleConns(),
			AcquireCount:         s.AcquireCount(),
			AcquireMs:            float64(s.AcquireDuration().Microseconds()) / 1000,
			EmptyAcquireCount:    s.EmptyAcquireCount(),
			EmptyAcquireWaitMs:   float64(s.EmptyAcquireWaitTime().Microseconds()) / 1000,
			CanceledAcquireCount: s.CanceledAcquireCount(),
		}
	}
}
