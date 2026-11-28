package loadgen

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func ms10(n int) []time.Duration {
	var out []time.Duration
	for i := 1; i <= n; i++ {
		out = append(out, time.Duration(i)*time.Millisecond)
	}
	return out
}

func TestNearestRank(t *testing.T) {
	ten := ms10(10)
	hundred := ms10(100)
	cases := []struct {
		name   string
		values []time.Duration
		p      float64
		want   time.Duration
	}{
		{"p50 of 10 is rank 5", ten, 50, 5 * time.Millisecond},
		{"p99 of 10 is rank 10", ten, 99, 10 * time.Millisecond},
		{"p100 is the max", ten, 100, 10 * time.Millisecond},
		{"p10 of 10 is rank 1", ten, 10, 1 * time.Millisecond},
		{"p11 of 10 rounds up to rank 2", ten, 11, 2 * time.Millisecond},
		{"p99 of 100 is rank 99", hundred, 99, 99 * time.Millisecond},
		{"p50 of 100 is rank 50", hundred, 50, 50 * time.Millisecond},
		// 7*100/100 must stay 7; 0.07*100 in floating point is 7.000000000000001.
		{"p7 of 100 is rank 7", hundred, 7, 7 * time.Millisecond},
		{"tiny p clamps to rank 1", hundred, 0.001, 1 * time.Millisecond},
		{"one element, p50", []time.Duration{7 * time.Millisecond}, 50, 7 * time.Millisecond},
		{"one element, p99", []time.Duration{7 * time.Millisecond}, 99, 7 * time.Millisecond},
		{"one element, p100", []time.Duration{7 * time.Millisecond}, 100, 7 * time.Millisecond},
		{"two elements, p50 is the lower", []time.Duration{9, 1}, 50, 1},
		{"unsorted input", []time.Duration{5, 1, 4, 2, 3}, 60, 3},
	}
	for _, c := range cases {
		got, ok := NearestRank(c.values, c.p)
		if !ok || got != c.want {
			t.Errorf("%s: got %v ok=%v, want %v", c.name, got, ok, c.want)
		}
	}
}

func TestNearestRankInvalid(t *testing.T) {
	if _, ok := NearestRank(nil, 50); ok {
		t.Error("empty input: ok = true")
	}
	for _, p := range []float64{0, -1, 100.5} {
		if _, ok := NearestRank(ms10(3), p); ok {
			t.Errorf("p=%v: ok = true", p)
		}
	}
}

func TestNearestRankDoesNotReorderInput(t *testing.T) {
	in := []time.Duration{3, 1, 2}
	NearestRank(in, 50)
	if in[0] != 3 || in[1] != 1 || in[2] != 2 {
		t.Errorf("input reordered: %v", in)
	}
}

// A slow server must not lower or delay the sends: with 300 ms answers and a
// 25 ms spacing, a closed loop would manage about 2 requests in the window.
func TestOpenLoopSlowServerDoesNotReduceSends(t *testing.T) {
	var hits, inFlight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(300 * time.Millisecond)
		inFlight.Add(-1)
	}))
	defer srv.Close()
	client := NewHTTPClient(5 * time.Second)

	const wantSends = 20 // 40/s for 500 ms
	started := time.Now()
	samples, err := RunOpenLoop(context.Background(), OpenLoopConfig{
		Rate: 40, Warmup: 0, Measure: 500 * time.Millisecond,
		Send: func(ctx context.Context, i int) (int, error) {
			resp, err := client.Get(srv.URL)
			if err != nil {
				return 0, err
			}
			resp.Body.Close()
			return resp.StatusCode, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != wantSends || int(hits.Load()) != wantSends {
		t.Fatalf("samples=%d server hits=%d, want %d", len(samples), hits.Load(), wantSends)
	}
	if peak.Load() < 5 {
		t.Errorf("peak concurrent requests = %d: sends waited for answers (closed loop)", peak.Load())
	}
	// Schedule 500 ms + one slow answer; a closed loop needs 20 x 300 ms = 6 s.
	if el := time.Since(started); el > 3*time.Second {
		t.Errorf("run took %s: sends were serialised behind slow answers", el)
	}
	for _, s := range samples {
		if !s.OK() || s.Latency < 300*time.Millisecond {
			t.Fatalf("sample %d: ok=%v latency=%s, want 2xx and >= 300ms", s.Index, s.OK(), s.Latency)
		}
	}
}

// If the generator itself is late (here: every wake-up is 80 ms late), the
// request is still charged from its intended time.
func TestOpenLoopLatencyCountsFromIntendedTime(t *testing.T) {
	const lag = 80 * time.Millisecond
	samples, err := RunOpenLoop(context.Background(), OpenLoopConfig{
		Rate: 20, Warmup: 0, Measure: 200 * time.Millisecond,
		Send: func(ctx context.Context, i int) (int, error) { return 200, nil }, // answers at once
		Sleep: func(ctx context.Context, until time.Time) {
			sleepUntil(ctx, until)
			time.Sleep(lag) // a stalled scheduler
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 4 {
		t.Fatalf("got %d samples, want 4", len(samples))
	}
	for _, s := range samples {
		if s.Latency < lag {
			t.Errorf("sample %d latency %s < scheduler lag %s: measured from the actual send, not the intended time", s.Index, s.Latency, lag)
		}
	}
}

func TestOpenLoopWarmupExcluded(t *testing.T) {
	// 100/s: spacing 10 ms. Warm-up 100 ms = slots 0-9, measured 200 ms = slots 10-29.
	samples, err := RunOpenLoop(context.Background(), OpenLoopConfig{
		Rate: 100, Warmup: 100 * time.Millisecond, Measure: 200 * time.Millisecond,
		Send: func(ctx context.Context, i int) (int, error) { return 200, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(samples) != 30 {
		t.Fatalf("sent %d, want 30 (warm-up requests are sent too)", len(samples))
	}
	for _, s := range samples {
		if want := s.Index >= 10; s.Measured != want {
			t.Errorf("sample %d: Measured=%v, want %v", s.Index, s.Measured, want)
		}
	}
	if ok, failed := CountMeasured(samples); ok != 20 || failed != 0 {
		t.Errorf("CountMeasured = %d, %d; want 20, 0", ok, failed)
	}
	if n := len(AckLatencies(samples)); n != 20 {
		t.Errorf("AckLatencies has %d values, want 20 (no warm-up)", n)
	}
}

func TestAckLatenciesLeaveOutFailures(t *testing.T) {
	samples := []Sample{
		{Measured: true, Status: 200, Latency: 1},
		{Measured: true, Status: 500, Latency: 99},
		{Measured: true, Err: context.DeadlineExceeded, Latency: 99},
		{Measured: false, Status: 200, Latency: 77},
	}
	got := AckLatencies(samples)
	if len(got) != 1 || got[0] != 1 {
		t.Errorf("AckLatencies = %v, want [1]", got)
	}
	if ok, failed := CountMeasured(samples); ok != 1 || failed != 2 {
		t.Errorf("CountMeasured = %d, %d; want 1, 2", ok, failed)
	}
}

func TestPlanRejectsBadInput(t *testing.T) {
	for _, c := range []struct {
		rate            float64
		warmup, measure time.Duration
	}{{0, 0, time.Second}, {-1, 0, time.Second}, {10, -1, time.Second}, {10, 0, 0}, {1e9, 0, time.Second}} {
		if _, _, err := Plan(c.rate, c.warmup, c.measure); err == nil {
			t.Errorf("Plan(%v, %v, %v) accepted", c.rate, c.warmup, c.measure)
		}
	}
	if iv, total, err := Plan(50, 10*time.Second, 60*time.Second); err != nil || iv != 20*time.Millisecond || total != 3500 {
		t.Errorf("Plan(50, 10s, 60s) = %v, %d, %v; want 20ms, 3500", iv, total, err)
	}
}

func TestPlainWorkerEnvPinsFaultsOff(t *testing.T) {
	env := PlainWorkerEnv([]string{"DATABASE_URL=x", "FAULT_CRASH_RATE=0.5", "FAULT_SEED=9", "FAULT_POISON=1",
		"WORKER_CRASH_AFTER_GRANT=1", "PATH=p"})
	last := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		last[k] = v // os/exec keeps the last value of a duplicate key
	}
	if last["FAULT_CRASH_RATE"] != "0" || last["FAULT_POISON"] != "0" || last["WORKER_CRASH_AFTER_GRANT"] != "0" {
		t.Errorf("fault switches not off: %v", last)
	}
	if _, ok := last["FAULT_SEED"]; ok {
		t.Error("FAULT_SEED passed through")
	}
	if last["DATABASE_URL"] != "x" || last["PATH"] != "p" {
		t.Errorf("ordinary variables lost: %v", last)
	}
}

func TestEventsCountAndUniqueIDs(t *testing.T) {
	cfg := simDefault(3)
	evs, err := Events(500, cfg, 100)
	if err != nil || len(evs) != 100 {
		t.Fatalf("Events = %d, %v; want 100", len(evs), err)
	}
	seen := map[string]bool{}
	for _, e := range evs {
		if seen[e.ID] {
			t.Fatalf("duplicate id %s", e.ID)
		}
		seen[e.ID] = true
	}
	if _, err := Events(1, cfg, 0); err == nil {
		t.Error("n=0 accepted")
	}
}

func TestResultLines(t *testing.T) {
	d := DrainResult{Workers: 2, K: 200, Processed: 200, Window: 2 * time.Second,
		DeadlocksBefore: 1, DeadlocksAfter: 1, MaxConnections: 100, ConnEstimate: 48, ConnPeak: 30}
	wantD := "RESULT mode=drain workers=2 k=200 processed=200 dead=0 drain_seconds=2.000000 events_per_sec=100.00 deadlocks_before=1 deadlocks_after=1 max_connections=100 conn_estimate=48 conn_peak=30"
	if got := d.Line(); got != wantD {
		t.Errorf("drain line:\n got %s\nwant %s", got, wantD)
	}
	r := RateResult{Rate: 20, Warmup: 2 * time.Second, Measure: 5 * time.Second, Workers: 1, Sent: 140, Measured: 100,
		AckOK: 100, AckP50: 1500 * time.Microsecond, AckP99: 4 * time.Millisecond, AckHasPercentiles: true,
		DB: LatencyStats{N: 100, P50: 250 * time.Millisecond, P99: 600 * time.Millisecond}, BacklogMax: 3, BacklogEnd: 1,
		MaxConnections: 100, ConnEstimate: 48, ConnPeak: 17}
	wantR := "RESULT mode=rate rate=20 warmup=2s measure=5s workers=1 sent=140 measured=100 ack_ok=100 ack_failed=0 ack_p50_ms=1.500 ack_p99_ms=4.000 db_n=100 db_p50_ms=250.000 db_p99_ms=600.000 db_missing=0 backlog_max=3 backlog_end=1 deadlocks_before=0 deadlocks_after=0 max_connections=100 conn_estimate=48 conn_peak=17"
	if got := r.Line(); got != wantR {
		t.Errorf("rate line:\n got %s\nwant %s", got, wantR)
	}
	if got := (RateResult{Rate: 5}).Line(); !strings.Contains(got, "ack_p50_ms=n/a") || !strings.Contains(got, "db_p99_ms=n/a") {
		t.Errorf("empty result should print n/a: %s", got)
	}
}

// TestOpenLoopStopsOnCancel: Ctrl+C cancels ctx; RunOpenLoop must stop
// scheduling, abort in-flight sends through ctx, and return promptly with
// ctx.Err() instead of waiting out the whole planned run.
func TestOpenLoopStopsOnCancel(t *testing.T) {
	_, total, err := Plan(100, 0, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	begin := time.Now()
	samples, err := RunOpenLoop(ctx, OpenLoopConfig{
		Rate: 100, Measure: 10 * time.Second,
		Send: func(ctx context.Context, i int) (int, error) {
			// A server that answers only after 2 s: a Send that ignored ctx
			// would make the run slow and its samples error-free.
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(2 * time.Second):
				return http.StatusOK, nil
			}
		},
	})
	if took := time.Since(begin); took > time.Second {
		t.Fatalf("RunOpenLoop returned after %s, want well under 1s after cancel", took)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(samples) == 0 || len(samples) >= total {
		t.Fatalf("got %d samples, want 0 < n < %d (scheduling must stop at cancel)", len(samples), total)
	}
	for _, s := range samples {
		if s.Err == nil {
			t.Fatalf("sample %d has no error; in-flight sends must be aborted by ctx", s.Index)
		}
	}
}
