// Command loadgen measures RelayGuard's throughput and latency.
//
//	loadgen drain  L1: preload K events with no worker running, then start N
//	               plain workers and time how long they take to empty the inbox.
//	               The receiver is not in the timed part.
//	loadgen rate   L2: send at a fixed rate (open loop) through the receiver and
//	               report ack latency, processed_at - received_at and backlog.
//
// Workers are plain bin/worker.exe processes started (and killed) by this
// program from its own process handles. It does not reuse sim.Supervisor:
// that one restarts, hard-kills and seeds faults, all of which would corrupt a
// load number. A worker that exits ends the run as a failure instead.
//
// Output is plain text meant to be pasted verbatim into results. Nothing here
// is evidence unless it is run from a clean tree (see Rule 3).
package main

import (
	"context"
	"debug/buildinfo"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/config"
	"github.com/Deepak1365/relayguard/internal/db"
	"github.com/Deepak1365/relayguard/internal/loadgen"
	"github.com/Deepak1365/relayguard/internal/sim"
)

const usage = "usage: loadgen drain|rate [flags]   (loadgen drain -h, loadgen rate -h)"

func main() {
	if len(os.Args) < 2 {
		log.Fatal(usage)
	}
	// Ctrl+C cancels ctx. run* then return normally, so their defers stop the
	// workers; os.Exit below is reached only after they have.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	var err error
	switch os.Args[1] {
	case "drain":
		err = runDrain(ctx, os.Args[2:])
	case "rate":
		err = runRate(ctx, os.Args[2:])
	default:
		stop()
		log.Fatal(usage)
	}
	interrupted := ctx.Err() != nil
	stop()
	if interrupted {
		// A half-finished run describes nothing. Normally no RESULT line was
		// printed, but Ctrl+C can land just after one was.
		log.Printf("loadgen: interrupted; treat any output of this run as incomplete (cause: %v)", err)
		os.Exit(130)
	}
	if err != nil {
		log.Printf("loadgen: %v", err)
		os.Exit(1)
	}
}

// connPeak keeps the highest number of backends seen in pg_stat_activity.
// It is a sampled value (about once a second), so a shorter spike can be missed.
type connPeak struct{ v atomic.Int64 }

func (p *connPeak) observe(ctx context.Context, pool *pgxpool.Pool) {
	n, err := loadgen.ConnCount(ctx, pool)
	if err != nil {
		return
	}
	for {
		cur := p.v.Load()
		if int64(n) <= cur || p.v.CompareAndSwap(cur, int64(n)) {
			return
		}
	}
}

func (p *connPeak) get() int { return int(p.v.Load()) }

// settleStats waits before deadlocks_after is read. Postgres backends flush
// their pg_stat_database counters when they exit or go idle (about 1 s), so a
// read right after the workers stop can undercount. A fixed wait is used
// instead of watching for the backends to disappear: loadgen cannot tell its
// own pool connections from the workers' (no application_name).
func settleStats(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
	}
}

// common holds what both subcommands share.
type common struct {
	url, health, workerBin string
	workers                int
	baseSeed               int64
	customers, maxInvoices int
	out                    string
}

func (c *common) register(fs *flag.FlagSet, defaultWorkers int) {
	fs.StringVar(&c.url, "url", "http://127.0.0.1:8080/webhooks/stripe", "receiver URL")
	fs.StringVar(&c.health, "health", "http://127.0.0.1:8080/healthz", "receiver health URL")
	fs.StringVar(&c.workerBin, "worker", `bin\worker.exe`, "worker binary to start (plain: no fault injection)")
	fs.IntVar(&c.workers, "workers", defaultWorkers, "number of worker processes this program starts, 0 to 8")
	fs.Int64Var(&c.baseSeed, "seed", 1000, "first generator seed; further seeds follow if more events are needed")
	fs.IntVar(&c.customers, "customers", 200, "customers per generated history (few customers = hot rows)")
	fs.IntVar(&c.maxInvoices, "max-invoices", 3, "max paid invoices per customer")
	fs.StringVar(&c.out, "out", "", "also write the output to this file")
}

func (c *common) validate(minWorkers int) error {
	if c.workers < minWorkers || c.workers > 8 {
		return fmt.Errorf("-workers must be %d to 8, got %d", minWorkers, c.workers)
	}
	if c.workers > 0 {
		if _, err := os.Stat(c.workerBin); err != nil {
			return fmt.Errorf("cannot find %s: build it first with .\\dev.ps1 build", c.workerBin)
		}
	}
	return nil
}

// env is the connected, checked environment of one run.
type env struct {
	pool   *pgxpool.Pool
	sender *sim.Sender
	w      io.Writer
	closer func()
}

// setup loads settings (the secret is read here and never printed), opens the
// output, connects, checks the receiver and refuses a non-empty inbox: pending
// counts and percentiles must contain this run's events only.
func (c *common) setup(ctx context.Context, client *http.Client) (*env, error) {
	if err := config.LoadDotEnv(".env"); err != nil {
		return nil, fmt.Errorf("loading settings: %w", err)
	}
	secret := os.Getenv("STRIPE_WEBHOOK_SECRET")
	if secret == "" {
		return nil, fmt.Errorf("STRIPE_WEBHOOK_SECRET is not set")
	}
	pool, err := db.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	e := &env{pool: pool, w: os.Stdout, closer: pool.Close}
	if c.out != "" {
		f, err := os.Create(c.out)
		if err != nil {
			pool.Close()
			return nil, fmt.Errorf("create %s: %w", c.out, err)
		}
		e.w = io.MultiWriter(os.Stdout, f)
		e.closer = func() { f.Close(); pool.Close() }
	}
	e.sender = &sim.Sender{URL: c.url, Secret: secret, HealthURL: c.health, Client: client}
	if !e.sender.WaitHealthy(15 * time.Second) {
		e.closer()
		return nil, fmt.Errorf("receiver not reachable at %s: is it running?", c.health)
	}
	n, err := loadgen.InboxRows(ctx, pool)
	if err != nil {
		e.closer()
		return nil, err
	}
	if n != 0 {
		e.closer()
		return nil, fmt.Errorf("inbox already has %d rows; run .\\dev.ps1 reset-data first so the numbers contain this run only", n)
	}
	return e, nil
}

func (e *env) printf(format string, args ...any) { fmt.Fprintf(e.w, format+"\n", args...) }

// header prints what a results section must quote: command, date, commits.
func (c *common) header(e *env, mode string) {
	e.printf("loadgen %s", mode)
	e.printf("command: %s", strings.Join(os.Args, " "))
	e.printf("date: %s", time.Now().UTC().Format(time.RFC3339))
	e.printf("loadgen binary: %s", selfBuildInfo())
	if c.workers > 0 {
		e.printf("worker binary: %s", binaryBuildInfo(c.workerBin))
	}
	lease := os.Getenv("WORKER_LEASE")
	if lease == "" {
		lease = "default"
	}
	e.printf("go: %s, logical CPUs: %d, workers started by loadgen: %d, worker lease: %s, fault injection: off for workers started by loadgen",
		runtime.Version(), runtime.NumCPU(), c.workers, lease)
}

// connLine records the connection budget: every worker, the receiver and this
// program each hold up to PoolSize() connections.
func connLine(ctx context.Context, e *env, workers int) (maxConn, estimate int, err error) {
	maxConn, err = loadgen.MaxConnections(ctx, e.pool)
	if err != nil {
		return 0, 0, err
	}
	estimate = loadgen.ConnEstimate(workers + 2)
	e.printf("connections: max_connections=%d, pool size per program=%d (max(4, NumCPU)), estimate=(workers %d + receiver + loadgen) x pool=%d",
		maxConn, loadgen.PoolSize(), workers, estimate)
	// An upper bound: pools open connections only as needed. But if the bound
	// exceeds the server limit, a "scaling" result may really be a connection
	// limit, so say so next to the numbers.
	if estimate > maxConn {
		e.printf("WARNING: the connection estimate exceeds max_connections; connection errors or queueing may limit this run (check the worker logs)")
	}
	return maxConn, estimate, nil
}

func runDrain(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("drain", flag.ExitOnError)
	var c common
	c.register(fs, 1)
	k := fs.Int("k", 2000, "events to preload")
	timeout := fs.Duration("timeout", 5*time.Minute, "max wait for the workers to empty the inbox")
	fs.Parse(args)
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if err := c.validate(1); err != nil {
		return err
	}
	events, err := loadgen.Events(c.baseSeed, histCfg(c), *k)
	if err != nil {
		return err
	}

	e, err := c.setup(ctx, loadgen.NewHTTPClient(10*time.Second))
	if err != nil {
		return err
	}
	defer e.closer()
	c.header(e, "drain")
	e.printf("k=%d customers=%d max-invoices=%d base-seed=%d", *k, c.customers, c.maxInvoices, c.baseSeed)
	e.printf("%s", loadgen.DrainCaveat)
	maxConn, estimate, err := connLine(ctx, e, c.workers)
	if err != nil {
		return err
	}

	// Preload: no worker is running yet, so every event waits as pending.
	t0 := time.Now()
	for i, ev := range events {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		status, err := e.sender.SendContext(ctx, ev.Payload)
		if err != nil || status < 200 || status >= 300 {
			return fmt.Errorf("preload event %d (%s): status %d, err %v", i, ev.ID, status, err)
		}
	}
	e.printf("preload: %d events through the receiver in %s (client wall clock, not part of the drain number)", *k, time.Since(t0).Round(time.Millisecond))
	if p, err := loadgen.PendingCount(ctx, e.pool); err != nil {
		return err
	} else if p != *k {
		return fmt.Errorf("after preload %d events are pending, want %d: is a worker already running?", p, *k)
	}

	dlBefore, err := loadgen.Deadlocks(ctx, e.pool)
	if err != nil {
		return err
	}
	start, err := loadgen.DBClockNow(ctx, e.pool)
	if err != nil {
		return err
	}
	ws, err := loadgen.StartWorkers(c.workerBin, c.workers, `bin\loadgen-worker`, loadgen.PlainWorkerEnv(os.Environ()))
	if err != nil {
		return err
	}
	defer ws.Stop()
	var peak connPeak
	if err := waitIdle(ctx, e.pool, ws, *timeout, &peak); err != nil {
		return err
	}
	ws.Stop() // stop before the final reads so no worker polls during them
	settleStats(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}

	dlAfter, err := loadgen.Deadlocks(ctx, e.pool)
	if err != nil {
		return err
	}
	st, err := loadgen.ReadDrainStats(ctx, e.pool)
	if err != nil {
		return err
	}
	counts, err := sim.InboxCounts(ctx, e.pool)
	if err != nil {
		return err
	}
	e.printf("inbox status counts: %v", counts)
	res := loadgen.DrainResult{Workers: c.workers, K: *k, Processed: st.Processed, Dead: st.Dead,
		Window: st.LastFinished.Sub(start), DeadlocksBefore: dlBefore, DeadlocksAfter: dlAfter,
		MaxConnections: maxConn, ConnEstimate: estimate, ConnPeak: peak.get()}
	e.printf("---")
	e.printf("%s", res.Line())
	if st.Processed != *k || st.Dead > 0 {
		return fmt.Errorf("processed=%d dead=%d for k=%d: the rate above does not describe a clean drain", st.Processed, st.Dead, *k)
	}
	return nil
}

// waitIdle polls until nothing is pending. A dead worker is an error: the
// remaining workers would finish, but the run would not be N workers.
func waitIdle(ctx context.Context, pool *pgxpool.Pool, ws *loadgen.WorkerSet, timeout time.Duration, peak *connPeak) error {
	deadline := time.Now().Add(timeout)
	var lastSample time.Time
	for {
		select {
		case err := <-ws.Failed():
			return err
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if time.Since(lastSample) >= time.Second {
			lastSample = time.Now()
			peak.observe(ctx, pool)
		}
		p, err := loadgen.PendingCount(ctx, pool)
		if err != nil {
			return err
		}
		if p == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("still %d pending after %s", p, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func histCfg(c common) sim.Config {
	cfg := sim.DefaultConfig()
	cfg.Customers = c.customers
	cfg.MaxInvoices = c.maxInvoices
	return cfg
}

type backlogSample struct {
	at      time.Duration
	pending int
}

func runRate(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("rate", flag.ExitOnError)
	var c common
	c.register(fs, 1)
	rate := fs.Float64("rate", 50, "events per second to send")
	warmup := fs.Duration("warmup", 10*time.Second, "warm-up before the measured window (sent, not measured)")
	measure := fs.Duration("measure", 60*time.Second, "measured window")
	drainTimeout := fs.Duration("drain-timeout", time.Minute, "max wait after the last send for the workers to finish")
	fs.Parse(args)
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if err := c.validate(0); err != nil {
		return err
	}
	_, total, err := loadgen.Plan(*rate, *warmup, *measure)
	if err != nil {
		return err
	}
	events, err := loadgen.Events(c.baseSeed, histCfg(c), total)
	if err != nil {
		return err
	}

	e, err := c.setup(ctx, loadgen.NewHTTPClient(10*time.Second))
	if err != nil {
		return err
	}
	defer e.closer()
	c.header(e, "rate")
	e.printf("rate=%g/s warmup=%s measure=%s scheduled=%d customers=%d max-invoices=%d base-seed=%d",
		*rate, *warmup, *measure, total, c.customers, c.maxInvoices, c.baseSeed)
	e.printf("open loop: request i is intended at start + i/rate and is never delayed by a slow answer; ack latency = ack time - intended time; only 2xx acks enter the percentiles, failures are counted")
	e.printf("%s; db_* percentiles cover the measured events that were acked 2xx; deadlocks_after is read after a fixed 2 s wait following the worker stop (backends flush pg_stat_database counters on exit or when idle), so a deadlock in the last moments could be missed; with -workers 0 loadgen stops no worker and the wait is only a delay", loadgen.LatencyCaveat)
	if c.workers == 0 {
		e.printf("workers: none started by loadgen (-workers 0); the numbers describe whatever workers you run yourself")
	}
	maxConn, estimate, err := connLine(ctx, e, c.workers)
	if err != nil {
		return err
	}
	dlBefore, err := loadgen.Deadlocks(ctx, e.pool)
	if err != nil {
		return err
	}

	var ws *loadgen.WorkerSet
	if c.workers > 0 {
		ws, err = loadgen.StartWorkers(c.workerBin, c.workers, `bin\loadgen-worker`, loadgen.PlainWorkerEnv(os.Environ()))
		if err != nil {
			return err
		}
		defer ws.Stop()
	}

	// Backlog sampler: pending count every second from the first send until the
	// drain wait ends.
	start := time.Now()
	stopSampler := make(chan struct{})
	samplerDone := make(chan []backlogSample, 1)
	var peak connPeak
	go func() {
		var got []backlogSample
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-stopSampler:
				samplerDone <- got
				return
			case <-tick.C:
				peak.observe(ctx, e.pool)
				if p, err := loadgen.PendingCount(ctx, e.pool); err == nil {
					got = append(got, backlogSample{at: time.Since(start), pending: p})
				}
			}
		}
	}()

	samples, err := loadgen.RunOpenLoop(ctx, loadgen.OpenLoopConfig{
		Rate: *rate, Warmup: *warmup, Measure: *measure,
		Send: func(ctx context.Context, i int) (int, error) { return e.sender.SendContext(ctx, events[i].Payload) },
	})
	if err != nil {
		close(stopSampler)
		return err
	}

	// Let the workers finish, so the DB percentiles cover every measured event.
	var drainErr error
	if ws != nil {
		drainErr = waitIdle(ctx, e.pool, ws, *drainTimeout, &peak)
	} else {
		drainErr = pollIdle(ctx, e.pool, *drainTimeout)
	}
	close(stopSampler)
	backlog := <-samplerDone
	if ws != nil {
		ws.Stop()
	}
	settleStats(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// A dead worker means the run measured a different configuration: no RESULT
	// line (drain mode behaves the same). A drain timeout still prints one, with
	// db_missing counting the unprocessed measured events.
	if errors.Is(drainErr, loadgen.ErrWorkerExited) {
		return fmt.Errorf("drain wait: %w; no RESULT line", drainErr)
	}

	var measuredIDs []string
	for _, s := range samples {
		if s.Measured && s.OK() {
			measuredIDs = append(measuredIDs, events[s.Index].ID)
		}
	}
	dlAfter, err := loadgen.Deadlocks(ctx, e.pool)
	if err != nil {
		return err
	}
	dbStats, err := loadgen.ReadLatency(ctx, e.pool, measuredIDs)
	if err != nil {
		return err
	}
	counts, err := sim.InboxCounts(ctx, e.pool)
	if err != nil {
		return err
	}

	res := loadgen.RateResult{Rate: *rate, Warmup: *warmup, Measure: *measure, Workers: c.workers,
		Sent: len(samples), DB: dbStats, DeadlocksBefore: dlBefore, DeadlocksAfter: dlAfter,
		MaxConnections: maxConn, ConnEstimate: estimate, ConnPeak: peak.get()}
	for _, s := range samples {
		if s.Measured {
			res.Measured++
		}
	}
	res.AckOK, res.AckFailed = loadgen.CountMeasured(samples)
	lat := loadgen.AckLatencies(samples)
	var ok50, ok99 bool
	res.AckP50, ok50 = loadgen.NearestRank(lat, 50)
	res.AckP99, ok99 = loadgen.NearestRank(lat, 99)
	res.AckHasPercentiles = ok50 && ok99

	e.printf("---")
	for _, b := range backlog {
		phase := "drain"
		switch {
		case b.at < *warmup:
			phase = "warmup"
		case b.at < *warmup+*measure:
			phase = "measure"
		}
		e.printf("backlog t=%.3fs phase=%s pending=%d", b.at.Seconds(), phase, b.pending)
		if b.at >= *warmup && b.at < *warmup+*measure {
			if b.pending > res.BacklogMax {
				res.BacklogMax = b.pending
			}
			res.BacklogEnd = b.pending // last sample inside the measured window
		}
	}
	e.printf("backlog_max and backlog_end use the samples with %s <= t < %s (the measured window)", *warmup, *warmup+*measure)
	e.printf("inbox status counts: %v", counts)
	e.printf("%s", res.Line())
	if drainErr != nil {
		return fmt.Errorf("drain wait: %w (db_missing in the line above counts the unprocessed measured events)", drainErr)
	}
	return nil
}

// pollIdle is waitIdle for workers the user runs: nothing to watch but the DB.
func pollIdle(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		p, err := loadgen.PendingCount(ctx, pool)
		if err != nil {
			return err
		}
		if p == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("still %d pending after %s", p, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func selfBuildInfo() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	return settingsString(info.Settings)
}

func binaryBuildInfo(path string) string {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return "unknown"
	}
	return settingsString(info.Settings)
}

func settingsString(settings []debug.BuildSetting) string {
	m := map[string]string{}
	for _, s := range settings {
		m[s.Key] = s.Value
	}
	rev, ok := m["vcs.revision"]
	if !ok {
		return "unknown"
	}
	mod := m["vcs.modified"]
	if mod == "" {
		mod = "unknown"
	}
	return fmt.Sprintf("vcs.revision=%s vcs.modified=%s", rev, mod)
}
