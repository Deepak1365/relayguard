package loadgen

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Deepak1365/relayguard/internal/dbtest"
)

func TestDBReadLatencyPercentiles(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// 10 processed events with waits 1..10 ms (inserted out of order), one
	// pending event, and one processed event that is not in the requested set.
	var ids []string
	for _, n := range []int{7, 1, 10, 3, 5, 2, 9, 4, 8, 6} {
		suffix := fmt.Sprintf("lat%02d", n)
		id := dbtest.InsertEvent(t, pool, suffix, "customer.created", dbtest.CustomerObject("cus_"+suffix))
		if _, err := pool.Exec(ctx, `UPDATE inbox SET received_at = $2::timestamptz, processed_at = $2::timestamptz + make_interval(secs => $3::float8 / 1000), status = 'done' WHERE id = $1`,
			id, base, float64(n)); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, dbtest.EventPrefix+suffix)
	}
	dbtest.InsertEvent(t, pool, "latpending", "customer.created", dbtest.CustomerObject("cus_latpending"))
	ids = append(ids, dbtest.EventPrefix+"latpending")
	other := dbtest.InsertEvent(t, pool, "latother", "customer.created", dbtest.CustomerObject("cus_latother"))
	if _, err := pool.Exec(ctx, `UPDATE inbox SET received_at = $2::timestamptz, processed_at = $2::timestamptz + interval '900 ms', status = 'done' WHERE id = $1`, other, base); err != nil {
		t.Fatal(err)
	}

	st, err := ReadLatency(ctx, pool, ids)
	if err != nil {
		t.Fatal(err)
	}
	// percentile_disc(0.5) of 1..10 ms is the 5th value, (0.99) the 10th.
	if st.N != 10 || st.P50 != 5*time.Millisecond || st.P99 != 10*time.Millisecond || st.Missing != 1 {
		t.Errorf("got %+v, want N=10 P50=5ms P99=10ms Missing=1", st)
	}

	// The SQL and the client-side NearestRank must agree on the same values.
	var waits []time.Duration
	for n := 1; n <= 10; n++ {
		waits = append(waits, time.Duration(n)*time.Millisecond)
	}
	for _, c := range []struct {
		p   float64
		got time.Duration
	}{{50, st.P50}, {99, st.P99}} {
		if want, _ := NearestRank(waits, c.p); want != c.got {
			t.Errorf("p%v: SQL %v, NearestRank %v", c.p, c.got, want)
		}
	}

	empty, err := ReadLatency(ctx, pool, []string{dbtest.EventPrefix + "nope"})
	if err != nil || empty.N != 0 || empty.P50 != 0 || empty.Missing != 1 {
		t.Errorf("no matching events: %+v, %v", empty, err)
	}
}

func TestDBDrainStatsAndCounts(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	if n, err := InboxRows(ctx, pool); err != nil || n != 0 {
		t.Fatalf("InboxRows on an empty inbox = %d, %v", n, err)
	}
	if s, err := ReadDrainStats(ctx, pool); err != nil || s.Processed != 0 || !s.LastFinished.IsZero() {
		t.Fatalf("ReadDrainStats on an empty inbox = %+v, %v", s, err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var last time.Time
	for i, status := range []string{"done", "done", "dead", "skipped"} {
		suffix := fmt.Sprintf("drain%d", i)
		id := dbtest.InsertEvent(t, pool, suffix, "customer.created", dbtest.CustomerObject("cus_"+suffix))
		at := base.Add(time.Duration(i+1) * time.Second)
		last = at
		if _, err := pool.Exec(ctx, `UPDATE inbox SET status = $2, processed_at = $3 WHERE id = $1`, id, status, at); err != nil {
			t.Fatal(err)
		}
	}
	dbtest.InsertEvent(t, pool, "drainpending", "customer.created", dbtest.CustomerObject("cus_drainpending"))

	s, err := ReadDrainStats(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if s.Processed != 4 || s.Dead != 1 || !s.LastFinished.Equal(last) {
		t.Errorf("got %+v, want Processed=4 Dead=1 LastFinished=%s", s, last)
	}
	if p, err := PendingCount(ctx, pool); err != nil || p != 1 {
		t.Errorf("PendingCount = %d, %v; want 1", p, err)
	}
	if n, err := InboxRows(ctx, pool); err != nil || n != 5 {
		t.Errorf("InboxRows = %d, %v; want 5", n, err)
	}
}

func TestDBServerSettingsAndClock(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	if n, err := MaxConnections(ctx, pool); err != nil || n < 1 {
		t.Errorf("MaxConnections = %d, %v", n, err)
	}
	if n, err := Deadlocks(ctx, pool); err != nil || n < 0 {
		t.Errorf("Deadlocks = %d, %v", n, err)
	}
	a, err := DBClockNow(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	b, err := DBClockNow(ctx, pool)
	if err != nil || b.Before(a) {
		t.Errorf("clock went backwards: %v then %v (%v)", a, b, err)
	}
}
