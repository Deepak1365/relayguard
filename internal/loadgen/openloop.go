package loadgen

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Sample is one scheduled send.
type Sample struct {
	Index    int
	Intended time.Time     // when the schedule said this request should go out
	Latency  time.Duration // ack time minus Intended (not minus the actual send time)
	Status   int
	Err      error
	Measured bool // false during warm-up
}

// OK is true for a 2xx answer.
func (s Sample) OK() bool { return s.Err == nil && s.Status >= 200 && s.Status < 300 }

// OpenLoopConfig describes a fixed-rate run.
type OpenLoopConfig struct {
	Rate    float64 // requests per second
	Warmup  time.Duration
	Measure time.Duration
	// Send performs request i and returns the HTTP status.
	Send func(ctx context.Context, i int) (int, error)
	// Sleep waits until the given time. Nil means a real timer. Tests use it to
	// make the scheduler late, which must not hide in the latency numbers.
	Sleep func(ctx context.Context, until time.Time)
}

// Plan returns the spacing between requests and how many are scheduled in
// warm-up plus measured window. Request i is intended at start + i*interval and
// is measured if i*interval >= warmup. Integer arithmetic keeps the split exact.
// The interval is truncated to whole nanoseconds, so when 1e9/rate is not an
// integer one slot can shift between warm-up and measured (e.g. rate=3: 31
// warm-up / 179 measured); measured= is printed so the actual split is visible.
func Plan(rate float64, warmup, measure time.Duration) (interval time.Duration, total int, err error) {
	if !(rate > 0) {
		return 0, 0, fmt.Errorf("rate must be > 0, got %v", rate)
	}
	if warmup < 0 || measure <= 0 {
		return 0, 0, fmt.Errorf("need warmup >= 0 and measure > 0, got %s and %s", warmup, measure)
	}
	interval = time.Duration(float64(time.Second) / rate)
	if interval < time.Microsecond {
		return 0, 0, fmt.Errorf("rate %v is too high for this scheduler (interval under 1us)", rate)
	}
	return interval, int((warmup + measure) / interval), nil
}

// RunOpenLoop sends on a fixed schedule and never waits for an answer before
// the next send: each request runs in its own goroutine. A slow server
// therefore cannot lower the number of requests sent (closed-loop generators
// do that, and thereby hide exactly the slow answers they should report:
// "coordinated omission"). Latency is ack time minus the INTENDED send time, so
// a request the generator itself launched late is charged for the delay.
//
// It returns when every request has been answered (the caller's Send must have
// its own timeout) or ctx is cancelled; samples of requests never scheduled
// are absent from the result.
func RunOpenLoop(ctx context.Context, cfg OpenLoopConfig) ([]Sample, error) {
	interval, total, err := Plan(cfg.Rate, cfg.Warmup, cfg.Measure)
	if err != nil {
		return nil, err
	}
	sleep := cfg.Sleep
	if sleep == nil {
		sleep = sleepUntil
	}
	samples := make([]Sample, total)
	var wg sync.WaitGroup
	start := time.Now()
	scheduled := 0
	for i := 0; i < total; i++ {
		offset := time.Duration(i) * interval
		intended := start.Add(offset)
		sleep(ctx, intended)
		if ctx.Err() != nil {
			break
		}
		scheduled++
		wg.Add(1)
		go func(i int, intended time.Time, measured bool) {
			defer wg.Done()
			status, err := cfg.Send(ctx, i)
			samples[i] = Sample{Index: i, Intended: intended, Latency: time.Since(intended),
				Status: status, Err: err, Measured: measured}
		}(i, intended, offset >= cfg.Warmup)
	}
	wg.Wait()
	samples = samples[:scheduled]
	return samples, ctx.Err()
}

func sleepUntil(ctx context.Context, until time.Time) {
	d := time.Until(until)
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// AckLatencies returns the latencies of measured (not warm-up) 2xx answers.
// Failed requests are counted separately by the caller: mixing a timeout into
// a latency percentile would be as misleading as dropping it.
func AckLatencies(samples []Sample) []time.Duration {
	var out []time.Duration
	for _, s := range samples {
		if s.Measured && s.OK() {
			out = append(out, s.Latency)
		}
	}
	return out
}

// CountMeasured returns how many measured samples were answered 2xx and how
// many failed (error or non-2xx).
func CountMeasured(samples []Sample) (ok, failed int) {
	for _, s := range samples {
		if !s.Measured {
			continue
		}
		if s.OK() {
			ok++
		} else {
			failed++
		}
	}
	return ok, failed
}

// NewHTTPClient returns a client that can hold many parallel keep-alive
// connections: with the default of 2 idle connections per host an open-loop
// run would measure connection setup, not the receiver.
func NewHTTPClient(timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = 512
	tr.MaxIdleConnsPerHost = 512
	return &http.Client{Timeout: timeout, Transport: tr}
}
