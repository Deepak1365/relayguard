package loadgen

import (
	"context"
	"fmt"
	"runtime"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// DBClockNow is the database's wall clock right now (clock_timestamp, not the
// transaction start). L1 uses it as the start of the drain so both ends of the
// interval come from the same clock.
func DBClockNow(ctx context.Context, pool *pgxpool.Pool) (time.Time, error) {
	var t time.Time
	if err := pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&t); err != nil {
		return time.Time{}, fmt.Errorf("read database clock: %w", err)
	}
	return t, nil
}

// InboxRows counts all inbox rows (any status).
func InboxRows(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inbox`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count inbox rows: %w", err)
	}
	return n, nil
}

// PendingCount counts events that are not finished yet.
func PendingCount(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inbox WHERE status = 'pending'`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count pending: %w", err)
	}
	return n, nil
}

// DrainStats summarises a finished drain.
type DrainStats struct {
	Processed    int       // rows with processed_at set (done, skipped, dead)
	Dead         int       // of those, dead-lettered
	LastFinished time.Time // max(processed_at)
}

// ReadDrainStats reads the numbers L1 needs. LastFinished is the zero time
// when nothing was processed.
func ReadDrainStats(ctx context.Context, pool *pgxpool.Pool) (DrainStats, error) {
	var s DrainStats
	var last *time.Time
	err := pool.QueryRow(ctx, `
		SELECT count(*), count(*) FILTER (WHERE status = 'dead'), max(processed_at)
		FROM inbox WHERE processed_at IS NOT NULL`).Scan(&s.Processed, &s.Dead, &last)
	if err != nil {
		return DrainStats{}, fmt.Errorf("read drain stats: %w", err)
	}
	if last != nil {
		s.LastFinished = *last
	}
	return s, nil
}

// LatencyStats is the processed_at - received_at distribution of a set of events.
type LatencyStats struct {
	N        int           // events with processed_at set
	P50, P99 time.Duration // percentile_disc over those events
	Missing  int           // requested events not processed (or not found)
}

// ReadLatency computes percentile_disc(0.5) and (0.99) of
// processed_at - received_at over the given events.
//
// Caveat to print next to every number from here: received_at and processed_at
// both default to now(), which in Postgres is the START time of the
// transaction. The difference is therefore the time from the receiver's insert
// until the worker's processing transaction began; it does not include the
// apply time inside that transaction (Q7: no schema change to store
// clock_timestamp()).
//
// The seconds are converted to whole microseconds inside SQL (numeric
// arithmetic) so no float rounding sneaks into a pasted number.
func ReadLatency(ctx context.Context, pool *pgxpool.Pool, eventIDs []string) (LatencyStats, error) {
	var st LatencyStats
	var p50, p99 *int64
	err := pool.QueryRow(ctx, `
		SELECT count(*),
		       (extract(epoch FROM percentile_disc(0.5)  WITHIN GROUP (ORDER BY processed_at - received_at)) * 1000000)::bigint,
		       (extract(epoch FROM percentile_disc(0.99) WITHIN GROUP (ORDER BY processed_at - received_at)) * 1000000)::bigint
		FROM inbox
		WHERE event_id = ANY($1) AND processed_at IS NOT NULL`, eventIDs).Scan(&st.N, &p50, &p99)
	if err != nil {
		return LatencyStats{}, fmt.Errorf("read latency percentiles: %w", err)
	}
	if p50 != nil {
		st.P50 = time.Duration(*p50) * time.Microsecond
	}
	if p99 != nil {
		st.P99 = time.Duration(*p99) * time.Microsecond
	}
	st.Missing = len(eventIDs) - st.N
	return st, nil
}

// Deadlocks reads pg_stat_database.deadlocks for the current database. It is a
// cumulative counter: report it before and after a run.
func Deadlocks(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	var n int64
	err := pool.QueryRow(ctx, `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("read deadlocks: %w", err)
	}
	return n, nil
}

// MaxConnections reads the server's max_connections.
func MaxConnections(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var n int
	if err := pool.QueryRow(ctx, `SELECT current_setting('max_connections')::int`).Scan(&n); err != nil {
		return 0, fmt.Errorf("read max_connections: %w", err)
	}
	return n, nil
}

// PoolSize is the connection limit pgxpool applies when MaxConns is not set,
// which is the case in internal/db: max(4, NumCPU).
func PoolSize() int {
	if n := runtime.NumCPU(); n > 4 {
		return n
	}
	return 4
}

// ConnEstimate is the most connections `processes` programs can hold open if
// each uses PoolSize(). An upper bound, not a measurement.
func ConnEstimate(processes int) int { return processes * PoolSize() }

// ConnCount is the number of backends connected to the current database right
// now (all programs, including this one): the measured counterpart of
// ConnEstimate.
func ConnCount(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count connections: %w", err)
	}
	return n, nil
}
