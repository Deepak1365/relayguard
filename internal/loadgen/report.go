package loadgen

import (
	"fmt"
	"time"

	"github.com/Deepak1365/relayguard/internal/sim"
)

// LatencyCaveat is printed next to every processed_at - received_at number.
const LatencyCaveat = "caveat: received_at and processed_at both default to now(), the transaction START time. " +
	"processed_at - received_at is the wait from the receiver's insert to the start of the worker's processing " +
	"transaction; it excludes the apply time inside that transaction (docs/phase10-plan.md Q7, no schema change)."

// DrainCaveat explains the two ends of the L1 interval.
const DrainCaveat = "caveat: start is the database clock (clock_timestamp) read just before the workers are launched, so it " +
	"includes process start-up and connecting (workers poll as soon as they start); the end is max(processed_at), a " +
	"transaction start time, so it excludes the last transaction's own apply time. deadlocks_after is read " +
	"after a fixed 2 s wait following the worker stop, because Postgres backends flush pg_stat_database counters on " +
	"exit or when idle (about 1 s); a deadlock in the last moments could still be missed."

// Events builds n events from consecutive seeds: Generate(baseSeed), then
// baseSeed+1, ... Event and customer ids carry the seed, so they never
// collide across seeds. The last history may be cut short, which is harmless:
// the app creates missing customers on demand.
func Events(baseSeed int64, cfg sim.Config, n int) ([]sim.Event, error) {
	if n < 1 {
		return nil, fmt.Errorf("need at least 1 event, got %d", n)
	}
	if cfg.Customers < 1 {
		return nil, fmt.Errorf("need at least 1 customer per history")
	}
	var out []sim.Event
	for s := baseSeed; len(out) < n; s++ {
		out = append(out, sim.Generate(s, cfg)...)
	}
	return out[:n], nil
}

// ms renders a duration as milliseconds with microsecond precision.
func ms(d time.Duration) string { return fmt.Sprintf("%.3f", float64(d)/float64(time.Millisecond)) }

// DrainResult is the outcome of an L1 run.
type DrainResult struct {
	Workers, K, Processed, Dead int
	Window                      time.Duration // max(processed_at) - start, database clock
	DeadlocksBefore             int64
	DeadlocksAfter              int64
	MaxConnections              int
	ConnEstimate                int
	ConnPeak                    int // highest pg_stat_activity count for the database seen while sampling
}

// Line is the single key=value summary line (the loadgen analogue of chaos's
// RESULT line). events_per_sec is computed from the window; the window itself
// is printed in microsecond precision next to it.
func (r DrainResult) Line() string {
	rate := 0.0
	if r.Window > 0 {
		rate = float64(r.Processed) / r.Window.Seconds()
	}
	return fmt.Sprintf("RESULT mode=drain workers=%d k=%d processed=%d dead=%d drain_seconds=%.6f events_per_sec=%.2f deadlocks_before=%d deadlocks_after=%d max_connections=%d conn_estimate=%d conn_peak=%d",
		r.Workers, r.K, r.Processed, r.Dead, r.Window.Seconds(), rate,
		r.DeadlocksBefore, r.DeadlocksAfter, r.MaxConnections, r.ConnEstimate, r.ConnPeak)
}

// RateResult is the outcome of an L2 run.
type RateResult struct {
	Rate                   float64
	Warmup, Measure        time.Duration
	Workers                int
	Sent, Measured         int
	AckOK, AckFailed       int
	AckP50, AckP99         time.Duration
	AckHasPercentiles      bool
	DB                     LatencyStats
	BacklogMax, BacklogEnd int
	DeadlocksBefore        int64
	DeadlocksAfter         int64
	MaxConnections         int
	ConnEstimate           int
	ConnPeak               int // highest pg_stat_activity count for the database seen while sampling
}

// Line is the single key=value summary line. Percentiles are in milliseconds
// with microsecond precision; "n/a" when there was nothing to compute them from.
func (r RateResult) Line() string {
	ack50, ack99 := "n/a", "n/a"
	if r.AckHasPercentiles {
		ack50, ack99 = ms(r.AckP50), ms(r.AckP99)
	}
	db50, db99 := "n/a", "n/a"
	if r.DB.N > 0 {
		db50, db99 = ms(r.DB.P50), ms(r.DB.P99)
	}
	return fmt.Sprintf("RESULT mode=rate rate=%g warmup=%s measure=%s workers=%d sent=%d measured=%d ack_ok=%d ack_failed=%d ack_p50_ms=%s ack_p99_ms=%s db_n=%d db_p50_ms=%s db_p99_ms=%s db_missing=%d backlog_max=%d backlog_end=%d deadlocks_before=%d deadlocks_after=%d max_connections=%d conn_estimate=%d conn_peak=%d",
		r.Rate, r.Warmup, r.Measure, r.Workers, r.Sent, r.Measured, r.AckOK, r.AckFailed,
		ack50, ack99, r.DB.N, db50, db99, r.DB.Missing, r.BacklogMax, r.BacklogEnd,
		r.DeadlocksBefore, r.DeadlocksAfter, r.MaxConnections, r.ConnEstimate, r.ConnPeak)
}
