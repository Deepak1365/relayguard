// chaos runs seeded experiments end to end. For each seed it:
//  1. empties the tables
//  2. generates a history and computes its correct outcome (the reference model)
//  3. delivers it, optionally with duplicates and reordering
//  4. waits for processing, then reports every way the database disagrees
//
// With -supervise it also runs the worker (or the naive receiver) itself,
// crashing it at fault points and hard-killing it at random moments.
//
// With -outbox (phase 9) it also runs a SYNTHETIC consumer (internal/sink)
// in-process, optionally supervises the relay (-supervise-relay), waits for
// the outbox to drain, and checks the consumer's effects.
package main

import (
	"context"
	"debug/buildinfo"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/config"
	"github.com/Deepak1365/relayguard/internal/db"
	"github.com/Deepak1365/relayguard/internal/sim"
	"github.com/Deepak1365/relayguard/internal/sink"
)

// workerMaxAttempts must match maxAttempts in cmd/worker: a dead-lettered
// poison event should record exactly this many attempts.
const workerMaxAttempts = 8

type runResult struct {
	seed        int64
	events      int
	deliveries  int
	stats       sim.DeliveryStats
	inbox       map[string]int
	violations  []sim.Violation
	elapsed     time.Duration
	undo        *sim.UndoReport           // nil unless -undo-all
	undoViol    int                       // violations found by the undo phase (included in violations)
	undoSkipped bool                      // -undo-all set, but skipped: events still pending (undo_skipped)
	comp        *sim.CompensationMeasures // nil unless the undo phase ran
	outbox      *sim.OutboxMeasures       // nil unless -outbox
}

// runConfig is what every seed of one run shares.
type runConfig struct {
	target         string
	cfg            sim.Config
	opts           sim.ChaosOptions
	retries        int
	timeout        time.Duration
	changeLogCheck bool
	undoAll        string
	sink           *sink.Sink  // nil unless -outbox
	sinkCfg        sink.Config // fault rates; Seed is set per seed
}

func main() {
	target := flag.String("target", "relayguard", "relayguard or naive (must match the receiver that is running)")
	seed := flag.Int64("seed", 1, "random seed: the same seed always produces the same history")
	seedsFlag := flag.String("seeds", "", "range of seeds, e.g. 1-20 (overrides -seed)")
	customers := flag.Int("customers", 20, "number of customers in each history")
	maxInvoices := flag.Int("max-invoices", 3, "max paid invoices per customer")
	dup := flag.Float64("dup", 0, "probability each event is delivered twice (0 to 1)")
	reorder := flag.Int("reorder", 0, "max positions an event can move from its true order (0 = in order)")
	providerRetries := flag.Int("provider-retries", 3, "how often a rejected delivery is resent, like a provider would")
	poison := flag.Int("poison", 0, "events per seed that crash the worker every time (relayguard, needs -supervise)")
	lease := flag.Duration("lease", time.Second, "WORKER_LEASE for the supervised worker (short keeps runs fast)")
	supervise := flag.String("supervise", "", "built worker (relayguard) or naive receiver (naive) for the harness to run, crash and restart")
	crashRate := flag.Float64("crash-rate", 0, "probability of crashing at each fault point (needs -supervise)")
	killInterval := flag.Duration("kill-interval", 0, "average time between hard kills, e.g. 2s (needs -supervise)")
	url := flag.String("url", "http://127.0.0.1:8080/webhooks/stripe", "receiver URL")
	health := flag.String("health", "http://127.0.0.1:8080/healthz", "receiver health URL")
	timeout := flag.Duration("timeout", 3*time.Minute, "max wait per seed for the worker to finish (relayguard)")
	out := flag.String("out", "", "also write a markdown results file, e.g. results/relayguard-crash.md")
	verbose := flag.Bool("v", false, "print violation examples for every failing seed")
	changeLogCheck := flag.Bool("changelog-check", true,
		"check change_log completeness and consistency (relayguard only); set false for workers built before phase 6, e.g. bin/worker-phase4.exe, which write no change_log")
	undoAll := flag.String("undo-all", "",
		"after each seed's forward checks, undo every done event with admin undo and check that nothing is left: newest or random (relayguard, needs -supervise)")
	outboxOn := flag.Bool("outbox", false,
		"run the SYNTHETIC consumer (sink) in-process, wait for the outbox to drain and check its effects (relayguard); with -target naive (needs -supervise) the naive receiver sends inline without keys and only effects are checked")
	sinkAddr := flag.String("sink-addr", "127.0.0.1:8091", "listen address of the in-process sink (with -outbox)")
	superviseRelay := flag.String("supervise-relay", "", "built relay for the harness to run, crash and restart (needs -outbox, relayguard)")
	sinkFailRate := flag.Float64("sink-fail-rate", 0, "probability the sink answers 503 before recording a request (0 to 1, needs -outbox)")
	sinkLostAckRate := flag.Float64("sink-lost-ack-rate", 0, "probability the sink records a request, then answers 500 (0 to 1, needs -outbox)")
	relayCrashRate := flag.Float64("relay-crash-rate", 0,
		"crash probability for the supervised relay, 0 to 1 (default: same as -crash-rate; needs -supervise-relay)")
	relayKillInterval := flag.Duration("relay-kill-interval", 0,
		"average time between hard kills of the relay (default: same as -kill-interval; 0 = none; needs -supervise-relay)")
	workers := flag.Int("workers", 1, "number of supervised copies of the -supervise program, 1 to 8 (relayguard; -kill-interval applies to each copy)")
	relays := flag.Int("relays", 1, "number of supervised copies of the -supervise-relay program, 1 to 8 (-relay-kill-interval applies to each copy)")
	flag.Parse()

	// flag.Visit lists only flags given on the command line. An explicit
	// -relay-kill-interval 0 (no kills) must differ from "not given" (inherit
	// the worker's value), which no sentinel value could express safely.
	relaySet := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { relaySet[f.Name] = true })

	if *target != "relayguard" && *target != "naive" {
		log.Fatalf("-target must be relayguard or naive, got %q", *target)
	}
	if (*crashRate > 0 || *killInterval > 0 || *poison > 0) && *supervise == "" {
		log.Fatal("-crash-rate, -kill-interval and -poison need -supervise")
	}
	if *poison > 0 && *target != "relayguard" {
		log.Fatal("-poison only applies to -target relayguard")
	}
	if err := validateUndoAll(*undoAll, *target, *changeLogCheck, *supervise); err != nil {
		log.Fatal(err)
	}
	if err := validateScale(*workers, *relays, *target, *supervise, *superviseRelay); err != nil {
		log.Fatal(err)
	}
	oo := outboxOptions{enabled: *outboxOn, target: *target, supervise: *supervise, superviseRelay: *superviseRelay,
		failRate: *sinkFailRate, lostAckRate: *sinkLostAckRate, changeLogCheck: *changeLogCheck, lease: *lease,
		relayCrashRate: *relayCrashRate, relayKillInterval: *relayKillInterval,
		relayCrashRateSet: relaySet["relay-crash-rate"], relayKillIntervalSet: relaySet["relay-kill-interval"]}
	if err := validateOutbox(oo); err != nil {
		log.Fatal(err)
	}
	oo.resolveRelayFaults(*crashRate, *killInterval)
	seeds, err := parseSeeds(*seedsFlag, *seed)
	if err != nil {
		log.Fatal(err)
	}
	if err := config.LoadDotEnv(".env"); err != nil {
		log.Fatalf("loading .env: %v", err)
	}
	secret := os.Getenv("STRIPE_WEBHOOK_SECRET")
	if secret == "" {
		log.Fatal("STRIPE_WEBHOOK_SECRET is not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatalf("database: %v", err)
	}

	// The sink starts before any supervised process, so the relay's first
	// send finds it listening. Listening here (not in a goroutine) makes a
	// busy -sink-addr fail the run at once.
	var snk *sink.Sink
	var sinkSrv *http.Server
	sinkURL := ""
	if *outboxOn {
		ln, err := net.Listen("tcp", *sinkAddr)
		if err != nil {
			log.Fatalf("sink: listen on %s: %v (is another chaos run using it? change -sink-addr)", *sinkAddr, err)
		}
		snk = sink.New(sink.Config{})
		sinkSrv = &http.Server{Handler: snk, ReadHeaderTimeout: 5 * time.Second}
		go sinkSrv.Serve(ln) //nolint:errcheck // returns ErrServerClosed on Close
		sinkURL = "http://" + ln.Addr().String() + "/"
	}

	// Check every binary before starting any supervisor, so a missing one
	// cannot leave already-started supervisors running as orphans.
	for _, p := range []string{*supervise, *superviseRelay} {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			log.Fatalf("cannot find %s: build it first with .\\dev.ps1 build", p)
		}
	}
	workerSups, relayCopies := buildSupervisors(supervisorSpec{
		workerPath: *supervise, relayPath: *superviseRelay, workers: *workers, relays: *relays,
		seed: seeds[0], crashRate: *crashRate, killInterval: *killInterval,
		relayCrashRate: oo.relayCrashRate, relayKillInterval: oo.relayKillInterval,
		workerEnv: superviseEnv(*lease, *poison > 0, sinkURL), relayEnv: relayEnv(sinkURL, *lease),
	})
	var sups, relaySups []*sim.Supervisor
	stopSups := func() {
		for _, s := range append(append([]*sim.Supervisor{}, sups...), relaySups...) {
			s.Stop()
		}
	}
	for i, s := range workerSups {
		if err := s.Start(); err != nil {
			stopSups()
			log.Fatalf("supervisor %d: %v", i, err)
		}
		sups = append(sups, s)
	}
	for j, s := range relayCopies {
		if err := s.Start(); err != nil {
			stopSups()
			log.Fatalf("relay supervisor %d: %v", j, err)
		}
		relaySups = append(relaySups, s)
	}
	exit := func(code int) {
		stopSups()
		if sinkSrv != nil {
			sinkSrv.Close()
		}
		pool.Close()
		os.Exit(code)
	}

	sender := &sim.Sender{URL: *url, Secret: secret, HealthURL: *health, Client: &http.Client{Timeout: 10 * time.Second}}
	if !sender.WaitHealthy(15 * time.Second) {
		log.Printf("receiver not reachable at %s: is it running?", *health)
		exit(2)
	}

	cfg := sim.DefaultConfig()
	cfg.Customers = *customers
	cfg.MaxInvoices = *maxInvoices
	opts := sim.ChaosOptions{DuplicateRate: *dup, ReorderWindow: *reorder, Poison: *poison}

	fmt.Printf("target=%s seeds=%d-%d customers=%d dup=%.2f reorder=%d poison=%d crash-rate=%.2f kill-interval=%s supervise=%q%s\n",
		*target, seeds[0], seeds[len(seeds)-1], *customers, *dup, *reorder, *poison, *crashRate, *killInterval, *supervise,
		relayHeaderSuffix(oo)+scaleFields(*workers, *relays))
	fmt.Println(strings.TrimPrefix(changeLogCheckLine(*target, *changeLogCheck), "- "))
	if *undoAll != "" {
		fmt.Println(strings.TrimPrefix(undoAllLine(*undoAll), "- "))
	}
	// Console only: the results file gains its outbox line only with -outbox,
	// so files of other runs keep their established format.
	fmt.Println(strings.TrimPrefix(outboxCheckLine(*target, *changeLogCheck, oo), "- "))

	rc := runConfig{target: *target, cfg: cfg, opts: opts, retries: *providerRetries, timeout: *timeout,
		changeLogCheck: *changeLogCheck, undoAll: *undoAll, sink: snk,
		sinkCfg: sink.Config{FailRate: *sinkFailRate, LostAckRate: *sinkLostAckRate}}
	var results []runResult
	for _, s := range seeds {
		r, err := runOne(ctx, pool, sender, rc, s)
		// A supervisor that hit its start limit stopped restarting its
		// program, so this seed's outcome (or its timeout) says nothing
		// reliable: fail loudly, never carry on with a reused fault seed.
		// Checked only after runOne returns (no ticker), so a trip mid-seed
		// is noticed up to -timeout late.
		if serr := supervisorsErr(sups, relaySups); serr != nil {
			log.Print(serr)
			exit(2)
		}
		if err != nil {
			log.Print(err)
			exit(2)
		}
		results = append(results, r)
		printRun(r, *verbose || len(seeds) == 1)
	}

	restarts, kills := sumSupervisors(sups)
	relayRestarts, relayKills := sumSupervisors(relaySups)
	failing, total, undone, undoRefusals, undoSkipped := 0, 0, 0, 0, 0
	var comp sim.CompensationMeasures
	for _, r := range results {
		total += len(r.violations)
		if len(r.violations) > 0 {
			failing++
		}
		if r.undo != nil {
			undone += r.undo.Undone
			undoRefusals += r.undo.Refusals
		}
		if c := r.comp; c != nil {
			comp.Compensations += c.Compensations
			comp.Cancellations += c.Cancellations
			comp.RetractionsUnmatched += c.RetractionsUnmatched
		}
		if r.undoSkipped {
			undoSkipped++
		}
	}
	fmt.Println("---")
	// The undo fields appear only for -undo-all runs, so RESULT lines of
	// other runs keep the format earlier results files quote.
	undoResult := ""
	if *undoAll != "" {
		undoResult = undoResultFields(undone, undoRefusals, undoSkipped, comp)
	}
	// Likewise the outbox fields appear only with -outbox (the CI gate parses
	// fields by name, so appending is safe; TestResultLineWithoutOutbox pins
	// the old format).
	outboxResult := ""
	if *outboxOn {
		outboxResult = outboxResultFields(sumOutbox(results), relayRestarts, relayKills)
	}
	// workers/relays come last and only when > 1, so single-process RESULT
	// lines stay byte-identical (TestResultLineScale).
	fmt.Println(resultLine(*target, len(results), failing, total, restarts, kills,
		undoResult+outboxResult+scaleFields(*workers, *relays)))

	if *out != "" {
		// -lease only reaches a worker the harness starts itself; with an
		// externally run worker, printing it would describe a setting that was
		// never applied.
		leaseLine := "- Worker lease: n/a (worker not supervised by the harness)"
		if *supervise != "" && *target == "relayguard" {
			leaseLine = fmt.Sprintf("- Worker lease: %s", *lease)
		}
		meta := []string{
			fmt.Sprintf("%s, poison events per seed: %d", leaseLine, *poison),
			changeLogCheckLine(*target, *changeLogCheck),
		}
		if *undoAll != "" {
			meta = append(meta, undoAllLine(*undoAll))
		}
		if *outboxOn {
			meta = append(meta, outboxCheckLine(*target, *changeLogCheck, oo),
				relayMetaLine(oo, relayRestarts, relayKills))
		}
		if *workers > 1 || *relays > 1 {
			meta = append(meta, scaleMetaLine(*workers, *relays, *superviseRelay != ""))
		}
		if *supervise != "" {
			meta = append(meta, "- Worker binary: "+binaryBuildInfo(*supervise))
		}
		if *superviseRelay != "" {
			meta = append(meta, "- Relay binary: "+binaryBuildInfo(*superviseRelay))
		}
		if err := writeMarkdown(*out, *target, meta, results, failing, total, restarts, kills, *undoAll != "", *outboxOn); err != nil {
			log.Printf("writing %s: %v", *out, err)
		} else {
			fmt.Printf("wrote %s\n", *out)
		}
	}
	if total > 0 {
		exit(1)
	}
	exit(0)
}

func runOne(ctx context.Context, pool *pgxpool.Pool, sender *sim.Sender, rc runConfig, seed int64) (runResult, error) {
	target, opts, timeout, changeLogCheck, undoAll := rc.target, rc.opts, rc.timeout, rc.changeLogCheck, rc.undoAll
	events := sim.Generate(seed, rc.cfg)
	exp := sim.Model(events)
	plan := sim.Plan(events, seed, opts)
	if err := sim.Reset(ctx, pool); err != nil {
		return runResult{}, fmt.Errorf("reset: %w", err)
	}
	// The relay is idle here (the previous seed waited for the outbox), so
	// nothing of the previous seed reaches the emptied sink. After a previous
	// seed's timeout a late send could still arrive; it would show as
	// effect_unexpected (another seed's event), next to that seed's failure.
	// Also, sim.Reset restarts outbox ids and the relay marks sent by id AND
	// status='pending' (no key check), so such a late send could mark the next
	// seed's same-id row sent: effect_missing, not only effect_unexpected
	// (possible later relay change: also match idempotency_key).
	if rc.sink != nil {
		sc := rc.sinkCfg
		sc.Seed = seed
		rc.sink.Reset(sc)
	}

	start := time.Now()
	r := runResult{seed: seed, events: len(events), deliveries: len(plan)}
	r.stats = sim.Deliver(sender, plan, rc.retries)

	var extra []sim.Violation
	var snap *sink.Snapshot // the sink after the outbox drained; nil without -outbox
	outboxLeft := 0         // rows still pending after a timed-out outbox wait (0 if it drained)
	if target == "relayguard" {
		counts, _, err := sim.WaitIdle(ctx, pool, timeout)
		if err != nil {
			return r, fmt.Errorf("waiting for worker: %w", err)
		}
		if sum(counts) == 0 {
			return r, fmt.Errorf("inbox is empty after delivery: is the RelayGuard receiver (not the naive one) running?")
		}
		r.inbox = counts
		// The worker enqueues while it applies, so the outbox can only drain
		// after the inbox has. A timeout is not an error: the rows still
		// pending are reported as outbox_not_sent by the check below.
		if rc.sink != nil {
			pending, timedOut, err := sim.WaitOutboxIdle(ctx, pool, timeout)
			if err != nil {
				return r, fmt.Errorf("waiting for relay: %w", err)
			}
			if timedOut {
				outboxLeft = pending
			}
			s := rc.sink.Snapshot()
			snap = &s
		}
		if n := counts["pending"]; n > 0 {
			extra = append(extra, sim.Violation{Kind: "unprocessed_event", Subject: "inbox", Detail: fmt.Sprintf("%d events still pending (is a worker running?)", n)})
		}
		// Exactly the poison events must be dead-lettered; nothing else.
		dead, err := sim.DeadEvents(ctx, pool)
		if err != nil {
			return r, fmt.Errorf("dead events: %w", err)
		}
		poisonIDs := map[string]bool{}
		for k := 0; k < opts.Poison; k++ {
			poisonIDs[sim.PoisonID(seed, k)] = true
		}
		deadSet := map[string]bool{}
		for _, d := range dead {
			deadSet[d.ID] = true
			if !poisonIDs[d.ID] {
				extra = append(extra, sim.Violation{Kind: "unexpected_dead", Subject: d.ID, Detail: "dead-lettered but not a poison event"})
				continue
			}
			// A poison event must be given up on after exactly the worker's
			// maximum, with a reason, however many claims crashes and kills cost.
			if d.Attempts != workerMaxAttempts || d.LastError == "" {
				extra = append(extra, sim.Violation{Kind: "poison_wrong_attempts", Subject: d.ID,
					Detail: fmt.Sprintf("dead with attempts=%d (want %d), last_error empty=%v", d.Attempts, workerMaxAttempts, d.LastError == "")})
			}
		}
		// Loop over k, not the map, so violations come out in a stable order.
		for k := 0; k < opts.Poison; k++ {
			if id := sim.PoisonID(seed, k); !deadSet[id] {
				extra = append(extra, sim.Violation{Kind: "poison_not_dead", Subject: id, Detail: "poison event was not dead-lettered"})
			}
		}
		// The change log must be a complete, consistent record of this
		// seed's effects. Only RelayGuard writes one: the naive receiver has
		// no change_log by design, so it is not checked, and
		// -changelog-check=false skips it for pre-phase-6 workers (see
		// changeLogCheckLine).
		if changeLogCheck {
			clv, err := sim.CheckChangeLog(ctx, pool, seed)
			if err != nil {
				return r, fmt.Errorf("change log check: %w", err)
			}
			extra = append(extra, clv...)
			// The outbox check rides on the same switch: -changelog-check=false
			// exists for workers built before phase 6 (bin/worker-phase4.exe),
			// which write no outbox either. Its DB rules run without -outbox
			// too; delivery and sink rules only with it.
			m, ov, err := sim.CheckOutbox(ctx, pool, seed, events, snap, rc.sink != nil)
			if err != nil {
				return r, fmt.Errorf("outbox check: %w", err)
			}
			if rc.sink != nil {
				r.outbox = &m
			}
			extra = append(extra, ov...)
		}
	} else {
		counts, err := sim.InboxCounts(ctx, pool)
		if err != nil {
			return r, fmt.Errorf("inbox: %w", err)
		}
		if sum(counts) > 0 {
			return r, fmt.Errorf("inbox has rows: the RelayGuard receiver seems to be running; use the naive one for -target naive")
		}
		// The naive handler sends before it answers, so in practice every
		// send of this seed has happened once Deliver returned: no settle
		// wait. Two cases can land later: a handler orphaned by the sender's
		// timeout, and a POST written just before a kill. Both are bounded
		// because errored deliveries wait for health. It writes no inbox or
		// outbox, so only the sink-side rules run (CheckNaiveEffects).
		if rc.sink != nil {
			m, nv := sim.CheckNaiveEffects(events, rc.sink.Snapshot())
			r.outbox = &m
			extra = append(extra, nv...)
		}
	}

	v, _, err := sim.CheckState(ctx, pool, seed, exp)
	if err != nil {
		return r, fmt.Errorf("check: %w", err)
	}
	r.violations = append(v, extra...)

	// Undo-all (experiment E4) runs after the forward checks, on the same
	// database, even if they found violations: its undo_* kinds keep the two
	// apart. It assumes an idle worker. WaitIdle does not guarantee that: on
	// timeout it returns with events still pending, which the supervised
	// worker may still be applying. Then the phase is skipped and the seed
	// fails with undo_skipped, rather than undoing a moving target. The same
	// for the outbox: if its wait timed out the relay is still moving rows,
	// and the guard would report that motion as undo_outbox_changed (first
	// difference only), which could hide a real undo fault behind it.
	if skip, ok := undoAllSkip(undoAll, r.inbox, outboxLeft); ok {
		r.undoSkipped = true
		r.undoViol = 1
		r.violations = append(r.violations, skip)
	} else if undoAll != "" {
		// Undo may change the outbox in exactly two ways (an email cannot be
		// unsent, so it is compensated): cancel a never-claimed original and
		// enqueue an undo_notice retraction. GuardedUndo snapshots the outbox
		// and the sink around the phase and reports anything else.
		//
		// The relay's wait for the retractions is INSIDE the guarded step, so
		// the guard's "after" snapshot is taken once the relay is idle again:
		// every effect that arrives during the phase is then covered by the
		// guard (only undo_notice effects may be new). Waiting outside would
		// leave a window in which a non-retraction effect (e.g. a stray resend
		// of a forward message) could arrive after the guard looked and before
		// CheckCompensation, which judges only undo_notice effects and
		// effects under cancelled keys, so nobody would report it.
		//
		// Without -outbox, an externally started relay could send pending
		// rows during the undo phase and cause a false undo_outbox_changed.
		var rep sim.UndoReport
		var uv []sim.Violation
		cv, afterSink, err := sim.GuardedUndo(ctx, pool, seed, func() *sink.Snapshot { return sinkSnapshot(rc.sink) }, func() error {
			var err error
			rep, uv, err = sim.UndoAll(ctx, pool, seed, undoAll)
			if err != nil {
				return err
			}
			// A timeout is not an error: retractions still pending are
			// reported as outbox_not_sent by CheckCompensation below.
			if rc.sink != nil {
				if _, _, err := sim.WaitOutboxIdle(ctx, pool, timeout); err != nil {
					return fmt.Errorf("waiting for relay after undo: %w", err)
				}
			}
			return nil
		})
		if err != nil {
			return r, fmt.Errorf("undo-all: %w", err)
		}
		uv = append(uv, cv...)
		// Only the retraction and cancel rules run here: the forward
		// CheckOutbox above ran before the phase, and the forward rules do
		// not model retractions. CheckCompensation gets the guard's own
		// "after" sink snapshot, so both judge the same sink state (a fresh
		// snapshot here could hold an effect neither judged). Without
		// -outbox there is no sink and no relay, so only the DB rules run
		// (delivery false), as for CheckOutbox. No test pins this argument
		// (only the compiler does): keep it afterSink, never a new snapshot.
		cm, compV, err := sim.CheckCompensation(ctx, pool, seed, events, afterSink, rc.sink != nil)
		if err != nil {
			return r, fmt.Errorf("compensation check: %w", err)
		}
		uv = append(uv, compV...)
		r.undo, r.comp, r.undoViol = &rep, &cm, len(uv)
		r.violations = append(r.violations, uv...)
	}
	r.elapsed = time.Since(start)
	return r, nil
}

// validateUndoAll rejects -undo-all where its result could not mean what it
// claims: the naive receiver writes no change_log to undo from; with the
// change_log check off, the run would say "check off" while the undo phase
// asserts "changelog 0"; and without -supervise the harness cannot vouch for
// which worker produced the state being undone (and it relies on the worker
// having drained the inbox, which WaitIdle only checks for relayguard).
func validateUndoAll(mode, target string, changeLogCheck bool, supervise string) error {
	switch {
	case mode == "":
		return nil
	case mode != sim.UndoAllNewest && mode != sim.UndoAllRandom:
		return fmt.Errorf("-undo-all must be %s or %s, got %q", sim.UndoAllNewest, sim.UndoAllRandom, mode)
	case target != "relayguard":
		return fmt.Errorf("-undo-all only applies to -target relayguard (the naive receiver writes no change_log)")
	case !changeLogCheck:
		return fmt.Errorf("-undo-all needs the change_log check: drop -changelog-check=false")
	case supervise == "":
		return fmt.Errorf("-undo-all needs -supervise")
	}
	return nil
}

// outboxOptions are the -outbox related flags, validated together.
type outboxOptions struct {
	enabled        bool
	target         string
	supervise      string
	superviseRelay string
	failRate       float64
	lostAckRate    float64
	changeLogCheck bool
	lease          time.Duration

	// Relay faults. As given on the command line until resolveRelayFaults
	// replaces them with the effective values; the Set flags say whether the
	// flag was given at all.
	relayCrashRate       float64
	relayKillInterval    time.Duration
	relayCrashRateSet    bool
	relayKillIntervalSet bool
}

// resolveRelayFaults fills in the effective relay fault load: the override
// when its flag was given, else the worker's value.
func (o *outboxOptions) resolveRelayFaults(workerRate float64, workerInterval time.Duration) {
	if !o.relayCrashRateSet {
		o.relayCrashRate = workerRate
	}
	if !o.relayKillIntervalSet {
		o.relayKillInterval = workerInterval
	}
}

// relayHeaderSuffix is the effective relay fault load for the header line;
// empty without -supervise-relay so other runs' headers stay byte-identical.
func relayHeaderSuffix(o outboxOptions) string {
	if o.superviseRelay == "" {
		return ""
	}
	return fmt.Sprintf(" relay-crash-rate=%.2f relay-kill-interval=%s", o.relayCrashRate, o.relayKillInterval)
}

// validateOutbox rejects flag combinations whose result could not mean what
// it claims: a relay with no consumer to send to, sink fault rates that
// would be silently ignored, and the outbox check switched off by
// -changelog-check=false while -outbox asks for it.
func validateOutbox(o outboxOptions) error {
	switch {
	case !validRate(o.failRate):
		return fmt.Errorf("-sink-fail-rate must be between 0 and 1, got %g", o.failRate)
	case !validRate(o.lostAckRate):
		return fmt.Errorf("-sink-lost-ack-rate must be between 0 and 1, got %g", o.lostAckRate)
	case (o.failRate > 0 || o.lostAckRate > 0) && !o.enabled:
		return fmt.Errorf("-sink-fail-rate and -sink-lost-ack-rate need -outbox")
	case o.superviseRelay != "" && !o.enabled:
		return fmt.Errorf("-supervise-relay needs -outbox (the relay needs the sink to send to)")
	case o.superviseRelay != "" && o.target != "relayguard":
		return fmt.Errorf("-supervise-relay only applies to -target relayguard")
	case o.enabled && o.target == "naive" && o.supervise == "":
		// Only a supervised naive receiver is started with SINK_URL; an
		// external one would send nothing and every message would be missing.
		return fmt.Errorf("-outbox with -target naive needs -supervise (the harness passes SINK_URL to the naive receiver it starts)")
	case o.enabled && !o.changeLogCheck:
		return fmt.Errorf("-outbox needs the outbox check, which -changelog-check=false switches off")
	case (o.relayCrashRateSet || o.relayKillIntervalSet) && o.superviseRelay == "":
		return fmt.Errorf("-relay-crash-rate and -relay-kill-interval need -supervise-relay")
	case !validRate(o.relayCrashRate):
		return fmt.Errorf("-relay-crash-rate must be between 0 and 1, got %g", o.relayCrashRate)
	case o.relayKillInterval < 0:
		return fmt.Errorf("-relay-kill-interval must be 0 or more, got %s", o.relayKillInterval)
	case o.superviseRelay != "" && relaySendTimeout(o.lease) <= 0:
		return fmt.Errorf("-lease %s is too short for the relay (its send timeout is half the lease)", o.lease)
	}
	return nil
}

// validRate is false for NaN too (both comparisons fail).
func validRate(r float64) bool { return r >= 0 && r <= 1 }

// relaySendTimeout is the RELAY_SEND_TIMEOUT the harness gives the relay:
// half its lease. The relay refuses to start unless the lease is longer than
// the send timeout (a send outliving the lease invites a second, overlapping
// send). Half leaves the other half for the claim and the outcome update;
// with the usual -lease 1s it is 500ms, far above a loopback round trip.
func relaySendTimeout(lease time.Duration) time.Duration { return lease / 2 }

// superviseEnv is the supervised worker's or naive receiver's environment
// beyond the inherited one. SINK_URL is ALWAYS passed, empty without -outbox:
// this process loads .env into its own environment and the supervisor hands
// that on, so a SINK_URL in .env would otherwise switch on the naive sender
// in runs that never asked for -outbox. The supervisor appends ExtraEnv after
// the inherited variables and os/exec keeps the last value of a duplicate
// key, so the explicit (possibly empty) entry wins. The worker ignores it.
func superviseEnv(lease time.Duration, poison bool, sinkURL string) []string {
	env := []string{"WORKER_LEASE=" + lease.String(), "SINK_URL=" + sinkURL}
	if poison {
		env = append(env, "FAULT_POISON=1")
	}
	return env
}

// relayEnv is the supervised relay's environment beyond the inherited one.
func relayEnv(sinkURL string, lease time.Duration) []string {
	return []string{
		"SINK_URL=" + sinkURL,
		"RELAY_LEASE=" + lease.String(),
		"RELAY_SEND_TIMEOUT=" + relaySendTimeout(lease).String(),
	}
}

// outboxCheckLine says which outbox rules ran, so "0 violations" cannot be
// read as covering more. The results file shows it only with -outbox.
func outboxCheckLine(target string, changeLogCheck bool, o outboxOptions) string {
	switch {
	case target != "relayguard" && o.enabled:
		return fmt.Sprintf("- Outbox check: naive, sink side only (SYNTHETIC in-process sink, sink-fail-rate %g, "+
			"sink-lost-ack-rate %g). The naive receiver writes no outbox and sends each message inline WITHOUT an "+
			"Idempotency-Key, so no outbox_* rule runs and effect_conflict cannot occur. The naive sender does not retry: "+
			"a sink 503 shows as effect_missing and a lost ack causes no resend (no duplicate). welcome/receipt: "+
			"effect_missing, effect_duplicate, effect_unexpected (event not in history, or wrong kind). subscription "+
			"notices: effect_duplicate and effect_unexpected, never missing (no stale concept). The gap to RelayGuard "+
			"combines inbox dedupe, outbox and keys; it does not isolate the key", o.failRate, o.lostAckRate)
	case target != "relayguard":
		return "- Outbox check: n/a (the naive receiver writes no outbox)"
	case !changeLogCheck:
		return "- Outbox check: off (flag -changelog-check=false, for workers that write no outbox)"
	case !o.enabled:
		return "- Outbox check: DB side only (outbox_missing, outbox_unexpected, outbox_bad_generation; no sink, delivery not judged)"
	}
	return fmt.Sprintf("- Outbox check: on (outbox_* and effect_* kinds; SYNTHETIC in-process sink that honours Idempotency-Key, "+
		"sink-fail-rate %g, sink-lost-ack-rate %g). effect_duplicate counts duplicate EFFECTS; raw duplicate deliveries are "+
		"measured (duplicates_absorbed), not judged. Expected subscription notices come from inbox status (weaker, "+
		"circular), cross-checked against the model for each subscription's last event only", o.failRate, o.lostAckRate)
}

// relayMetaLine describes the relay for the results file (-outbox only).
func relayMetaLine(o outboxOptions, restarts, kills int) string {
	if o.target == "naive" {
		return "- Relay: n/a (the naive receiver sends inline; there is no relay)"
	}
	if o.superviseRelay == "" {
		return "- Relay: not supervised by the harness (lease and restarts n/a)"
	}
	return fmt.Sprintf("- Relay: lease %s, send timeout %s, crash-rate %.2f, kill-interval %s, process restarts %d (of which hard kills: %d)",
		o.lease, relaySendTimeout(o.lease), o.relayCrashRate, o.relayKillInterval, restarts, kills)
}

// validateScale checks -workers and -relays. Each copy needs its own supervisor
// to exist, so more than one needs the matching -supervise flag; the naive
// receiver owns port 8080 and only one can run.
func validateScale(workers, relays int, target, supervise, superviseRelay string) error {
	switch {
	case workers < 1 || workers > sim.MaxSupervisors:
		return fmt.Errorf("-workers must be between 1 and %d, got %d", sim.MaxSupervisors, workers)
	case relays < 1 || relays > sim.MaxSupervisors:
		return fmt.Errorf("-relays must be between 1 and %d, got %d", sim.MaxSupervisors, relays)
	case workers > 1 && supervise == "":
		return fmt.Errorf("-workers > 1 needs -supervise")
	case workers > 1 && target == "naive":
		return fmt.Errorf("-workers > 1 does not apply to -target naive (one naive receiver can own port 8080)")
	case relays > 1 && superviseRelay == "":
		return fmt.Errorf("-relays > 1 needs -supervise-relay")
	}
	return nil
}

// supervisorSpec is what buildSupervisors needs. A path left empty builds no
// supervisors of that kind.
type supervisorSpec struct {
	workerPath, relayPath           string
	workers, relays                 int
	seed                            int64
	crashRate, relayCrashRate       float64
	killInterval, relayKillInterval time.Duration
	workerEnv, relayEnv             []string
}

// buildSupervisors constructs (does not start) every worker and relay copy.
// Each copy gets its own SeedOffset, log file and start limit; kept apart from
// main so a test can check that no copy shares a FAULT_SEED stream.
// The relay's crash rate and kill interval default to the worker's but can be
// lightened (-relay-*): the relay dies after 8 faulted attempts in a row, so a
// shared load can dead-letter a row.
func buildSupervisors(sp supervisorSpec) (workers, relays []*sim.Supervisor) {
	if sp.workerPath != "" {
		for i := 0; i < sp.workers; i++ {
			workers = append(workers, &sim.Supervisor{
				Path: sp.workerPath, LogPath: supervisorLogPath("supervised", i),
				CrashRate: sp.crashRate, KillInterval: sp.killInterval, Seed: sp.seed,
				SeedOffset: sim.WorkerSeedOffset(i), MaxStarts: sim.MaxStartsPerSupervisor,
				ExtraEnv: sp.workerEnv,
			})
		}
	}
	if sp.relayPath != "" {
		for j := 0; j < sp.relays; j++ {
			relays = append(relays, &sim.Supervisor{
				Path: sp.relayPath, LogPath: supervisorLogPath("relay-supervised", j),
				CrashRate: sp.relayCrashRate, KillInterval: sp.relayKillInterval, Seed: sp.seed,
				SeedOffset: sim.RelaySeedOffsetFor(j), MaxStarts: sim.MaxStartsPerSupervisor,
				ExtraEnv: sp.relayEnv,
			})
		}
	}
	return workers, relays
}

// supervisorLogPath keeps index 0 at bin/<base>.log (CI uploads that path) and
// gives the others bin/<base>-<i>.log.
func supervisorLogPath(base string, i int) string {
	if i == 0 {
		return filepath.Join("bin", base+".log")
	}
	return filepath.Join("bin", fmt.Sprintf("%s-%d.log", base, i))
}

// sumSupervisors adds up restarts and hard kills over supervisors.
func sumSupervisors(sups []*sim.Supervisor) (restarts, kills int) {
	for _, s := range sups {
		restarts += s.Restarts()
		kills += s.Kills()
	}
	return restarts, kills
}

// supervisorsErr is the first supervisor error (start limit reached), if any.
func supervisorsErr(groups ...[]*sim.Supervisor) error {
	for _, g := range groups {
		for _, s := range g {
			if err := s.Err(); err != nil {
				return fmt.Errorf("supervisor failed: %w", err)
			}
		}
	}
	return nil
}

// scaleFields is the " workers=N relays=M" suffix of the header and RESULT
// lines. A count appears only when > 1, so single-process lines are unchanged.
func scaleFields(workers, relays int) string {
	s := ""
	if workers > 1 {
		s += fmt.Sprintf(" workers=%d", workers)
	}
	if relays > 1 {
		s += fmt.Sprintf(" relays=%d", relays)
	}
	return s
}

// scaleMetaLine is the results-file line for multi-process runs. The kill
// intervals are per process, which the reader must know to compare fault load.
func scaleMetaLine(workers, relays int, relaySupervised bool) string {
	relayText := "relay copies: n/a"
	if relaySupervised {
		relayText = fmt.Sprintf("relay copies: %d", relays)
	}
	return fmt.Sprintf("- Processes: worker copies: %d, %s. Restart and hard-kill counts are sums over all copies. "+
		"-kill-interval and -relay-kill-interval apply to EACH process, so the total kill rate grows with the number of copies", workers, relayText)
}

// resultLine is the RESULT line; suffix holds the optional per-mode fields.
func resultLine(target string, seeds, failing, total, restarts, kills int, suffix string) string {
	return fmt.Sprintf("RESULT target=%s seeds=%d failing_seeds=%d violations=%d restarts=%d hard_kills=%d%s",
		target, seeds, failing, total, restarts, kills, suffix)
}

// outboxResultFields is the -outbox suffix of the RESULT line.
func outboxResultFields(m sim.OutboxMeasures, relayRestarts, relayKills int) string {
	return fmt.Sprintf(" outbox_rows=%d raw_deliveries=%d effects=%d duplicates_absorbed=%d relay_restarts=%d relay_kills=%d",
		m.Rows, m.RawDeliveries, m.Effects, m.Absorbed, relayRestarts, relayKills)
}

// sumOutbox adds up the seeds' outbox measures.
func sumOutbox(results []runResult) sim.OutboxMeasures {
	var t sim.OutboxMeasures
	for _, r := range results {
		if m := r.outbox; m != nil {
			t.Rows += m.Rows
			t.RawDeliveries += m.RawDeliveries
			t.Effects += m.Effects
			t.Absorbed += m.Absorbed
			t.InjectedFailures += m.InjectedFailures
			t.LostAcks += m.LostAcks
		}
	}
	return t
}

// outboxLine is the console summary of one seed's outbox measures.
func outboxLine(m *sim.OutboxMeasures) string {
	return fmt.Sprintf("outbox: rows=%d raw_deliveries=%d effects=%d duplicates_absorbed=%d sink_503=%d sink_lost_acks=%d",
		m.Rows, m.RawDeliveries, m.Effects, m.Absorbed, m.InjectedFailures, m.LostAcks)
}

// sinkSnapshot returns the sink's current record, or nil without a sink.
func sinkSnapshot(s *sink.Sink) *sink.Snapshot {
	if s == nil {
		return nil
	}
	snap := s.Snapshot()
	return &snap
}

// undoAllSkip says whether a seed's undo phase must be skipped: it needs the
// worker and the relay idle. Pending events after WaitIdle (a timeout) mean
// the worker may not be; outboxPending > 0 (rows left after WaitOutboxIdle
// timed out) means the relay may not be. The returned violation makes the
// seed fail, so a skipped phase can never read as a passed one; that seed
// already fails with unprocessed_event or outbox_not_sent as well.
func undoAllSkip(mode string, inbox map[string]int, outboxPending int) (sim.Violation, bool) {
	switch {
	case mode == "":
		return sim.Violation{}, false
	case inbox["pending"] > 0:
		return sim.Violation{Kind: sim.KindUndoSkipped, Subject: "inbox",
			Detail: fmt.Sprintf("undo-all %s not run: %d events still pending after the wait, so the worker may still be applying events", mode, inbox["pending"])}, true
	case outboxPending > 0:
		return sim.Violation{Kind: sim.KindUndoSkipped, Subject: "outbox",
			Detail: fmt.Sprintf("undo-all %s not run: %d outbox rows still pending after the wait, so the relay may still be sending", mode, outboxPending)}, true
	}
	return sim.Violation{}, false
}

// undoAllLine is the header line for -undo-all runs, saying what the undo
// phase asserts, so "0 violations" cannot be read as covering less, and what
// the refusal counts count.
func undoAllLine(mode string) string {
	return fmt.Sprintf("- Undo-all: %s (after forward checks; asserts empty tables, all undone, changelog 0, probes refused, "+
		"outbox changed only by cancels and undo_notice retractions (compensation rules; sink side only with -outbox); "+
		"undo_refusals and Refusals count refusals in the undo loop only, not the probes' expected refusals)", mode)
}

// undoResultFields is the -undo-all suffix of the RESULT line. undo_skipped
// is there so a run whose undo phase never ran cannot read as a quiet success
// from undone alone (a skipped seed adds 0 to it). The compensation fields
// (summed over the seeds whose undo phase ran) come after the established
// ones, so a by-name parser of older lines is unaffected.
func undoResultFields(undone, refusals, skipped int, c sim.CompensationMeasures) string {
	return fmt.Sprintf(" undone=%d undo_refusals=%d undo_skipped=%d compensations=%d cancellations=%d retractions_unmatched=%d",
		undone, refusals, skipped, c.Compensations, c.Cancellations, c.RetractionsUnmatched)
}

// compensationLine is the console summary of what one seed's undo phase did
// with the outbox: measured numbers, not a verdict (violations are listed
// with the other kinds). retractions_unmatched is always 0 without a sink.
func compensationLine(c *sim.CompensationMeasures) string {
	return fmt.Sprintf("compensation: retractions=%d cancellations=%d retractions_unmatched=%d",
		c.Compensations, c.Cancellations, c.RetractionsUnmatched)
}

// undoSkippedLine is the console line for a seed whose undo phase was skipped.
func undoSkippedLine() string {
	return "undo: skipped (events or outbox rows still pending; see undo_skipped) undone=0"
}

// undoLine is the console summary of one seed's undo phase.
func undoLine(r *sim.UndoReport, violations int) string {
	kinds := ""
	if len(r.RefusalKinds) > 0 {
		kinds = " " + formatCounts(r.RefusalKinds)
	}
	return fmt.Sprintf("undo: mode=%s undone=%d refusals=%d%s passes=%d probes=%d violations=%d",
		r.Mode, r.Undone, r.Refusals, kinds, r.Passes, r.Probes, violations)
}

// changeLogCheckLine says whether the change_log check ran, for the console
// and the results file, so a file with 0 violations cannot be read as
// covering a check it never made.
func changeLogCheckLine(target string, enabled bool) string {
	switch {
	case target != "relayguard":
		return "- Change log check: n/a (the naive receiver writes no change_log)"
	case !enabled:
		return "- Change log check: off (flag -changelog-check=false)"
	default:
		return "- Change log check: on (changelog_* violation kinds)"
	}
}

func printRun(r runResult, examples bool) {
	inbox := ""
	if r.inbox != nil {
		inbox = " inbox[" + formatCounts(r.inbox) + "]"
	}
	fmt.Printf("seed=%-4d events=%-4d deliveries=%-4d provider_retries=%-3d gave_up=%-3d%s violations=%d (%s)\n",
		r.seed, r.events, r.deliveries, r.stats.ProviderRetries, r.stats.GaveUp, inbox,
		len(r.violations), r.elapsed.Round(time.Millisecond))
	if r.undo != nil {
		fmt.Printf("    %s\n", undoLine(r.undo, r.undoViol))
	}
	if r.comp != nil {
		fmt.Printf("    %s\n", compensationLine(r.comp))
	}
	if r.undoSkipped {
		fmt.Printf("    %s\n", undoSkippedLine())
	}
	if r.outbox != nil {
		fmt.Printf("    %s\n", outboxLine(r.outbox))
	}
	if examples && len(r.violations) > 0 {
		fmt.Printf("    kinds: %s\n", kindsSummary(r.violations))
		for i, v := range r.violations {
			if i == 5 {
				fmt.Printf("    ... and %d more\n", len(r.violations)-5)
				break
			}
			fmt.Printf("    %-26s %-16s %s\n", v.Kind, v.Subject, v.Detail)
		}
	}
}

// writeMarkdown writes a results file. meta holds extra header lines
// (each starting with "- "), placed after the command line.
func writeMarkdown(path, target string, meta []string, results []runResult, failing, total, restarts, kills int, undo, outbox bool) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Chaos run: %s\n\n", target)
	fmt.Fprintf(&b, "- Date: %s\n", time.Now().Format("2006-01-02 15:04"))
	fmt.Fprintf(&b, "- Commit: `%s`\n", gitCommit())
	fmt.Fprintf(&b, "- Command: `chaos %s`\n", strings.Join(os.Args[1:], " "))
	for _, line := range meta {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "- Data: synthetic seeded histories on a local machine (not production traffic)\n\n")
	fmt.Fprintf(&b, "**Seeds: %d, failing seeds: %d, violations: %d, process restarts: %d (of which hard kills: %d)**\n\n",
		len(results), failing, total, restarts, kills)
	b.WriteString(tableHeader(undo, outbox))
	for _, r := range results {
		b.WriteString(tableRow(r, undo, outbox))
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// tableHeader is the results table header. The undo columns exist only for
// -undo-all runs and the outbox columns only for -outbox runs, so files of
// other runs keep their established format.
func tableHeader(undo, outbox bool) string {
	cols := []string{"Seed", "Events", "Deliveries", "Provider retries", "Gave up", "Inbox"}
	if undo {
		cols = append(cols, "Undone", "Refusals", "Passes", "Retractions", "Cancellations", "Unmatched")
	}
	if outbox {
		cols = append(cols, "Outbox rows", "Raw deliveries", "Effects", "Absorbed")
	}
	cols = append(cols, "Violations", "Kinds")
	return "| " + strings.Join(cols, " | ") + " |\n" + strings.Repeat("|---", len(cols)) + "|\n"
}

func tableRow(r runResult, undo, outbox bool) string {
	inbox := "-"
	if r.inbox != nil {
		inbox = formatCounts(r.inbox)
	}
	kinds := "-"
	if len(r.violations) > 0 {
		kinds = kindsSummary(r.violations)
	}
	extraCols := ""
	if undo {
		extraCols = "- | - | - | - | - | - | "
		if r.undoSkipped {
			extraCols = "skipped | - | - | - | - | - | "
		}
		if r.undo != nil {
			extraCols = fmt.Sprintf("%d | %d | %d | ", r.undo.Undone, r.undo.Refusals, r.undo.Passes)
			if c := r.comp; c != nil {
				extraCols += fmt.Sprintf("%d | %d | %d | ", c.Compensations, c.Cancellations, c.RetractionsUnmatched)
			} else {
				extraCols += "- | - | - | "
			}
		}
	}
	if outbox {
		if m := r.outbox; m != nil {
			extraCols += fmt.Sprintf("%d | %d | %d | %d | ", m.Rows, m.RawDeliveries, m.Effects, m.Absorbed)
		} else {
			extraCols += "- | - | - | - | "
		}
	}
	return fmt.Sprintf("| %d | %d | %d | %d | %d | %s | %s%d | %s |\n",
		r.seed, r.events, r.deliveries, r.stats.ProviderRetries, r.stats.GaveUp, inbox, extraCols, len(r.violations), kinds)
}

func parseSeeds(spec string, single int64) ([]int64, error) {
	if spec == "" {
		return []int64{single}, nil
	}
	from, to, isRange := strings.Cut(spec, "-")
	a, err := strconv.ParseInt(strings.TrimSpace(from), 10, 64)
	if err != nil {
		return nil, fmt.Errorf("bad -seeds %q", spec)
	}
	b := a
	if isRange {
		if b, err = strconv.ParseInt(strings.TrimSpace(to), 10, 64); err != nil || b < a {
			return nil, fmt.Errorf("bad -seeds %q (use e.g. 1-20)", spec)
		}
	}
	var seeds []int64
	for s := a; s <= b; s++ {
		seeds = append(seeds, s)
	}
	return seeds, nil
}

func gitCommit() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	commit := strings.TrimSpace(string(out))
	// A results file must not claim a commit it was not built from: uncommitted
	// changes to tracked files mean the binary may differ from that commit.
	// Untracked files (new results, scratch notes) do not count.
	status, err := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output()
	if err != nil {
		return commit + "-unknown-status"
	}
	if strings.TrimSpace(string(status)) != "" {
		commit += "-dirty"
	}
	return commit
}

// binaryBuildInfo reports the VCS stamp Go embedded in the supervised binary.
// The harness's own commit says nothing about a binary built earlier, perhaps
// from another commit or a dirty tree, so the binary must speak for itself.
func binaryBuildInfo(path string) string {
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return "unknown"
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	rev, ok := settings["vcs.revision"]
	if !ok {
		return "unknown"
	}
	modified := settings["vcs.modified"]
	if modified == "" {
		modified = "unknown"
	}
	return fmt.Sprintf("vcs.revision=%s vcs.modified=%s", rev, modified)
}

func kindsSummary(vs []sim.Violation) string {
	byKind := map[string]int{}
	for _, v := range vs {
		byKind[v.Kind]++
	}
	return formatCounts(byKind)
}

func sum(counts map[string]int) int {
	n := 0
	for _, c := range counts {
		n += c
	}
	return n
}

func formatCounts(counts map[string]int) string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%d", k, counts[k])
	}
	return strings.Join(parts, " ")
}
