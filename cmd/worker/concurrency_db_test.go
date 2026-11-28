package main

// Concurrency proofs (phase 10 step 10b): several real workers (claim +
// process, the code cmd/worker runs) on the same rows at the same time. Same
// rules as main_db_test.go: skipped unless DB tests are enabled, run through
// `dev.ps1 db-test`.
//
// A concurrency test that never contends proves nothing, so each test first
// makes the contention it is about happen and checks that it did: a lock
// wait seen in pg_stat_activity, or (hot customer) a rendezvous of two
// transactions on the same customer before either takes the row lock.
//
// The lock-order argument these tests support is written down at app.Apply
// (internal/app/apply.go) and in docs/decisions/0009.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/app"
	"github.com/Deepak1365/relayguard/internal/changelog"
	"github.com/Deepak1365/relayguard/internal/db"
	"github.com/Deepak1365/relayguard/internal/dbtest"
	"github.com/Deepak1365/relayguard/internal/outbox"
	"github.com/Deepak1365/relayguard/internal/sim"
	"github.com/Deepak1365/relayguard/internal/stripeevent"
)

// workerPool opens a separate pool for the concurrent workers, tagged with
// application_name so pg_stat_activity can tell its backends from the test's
// own. maxConns is set explicitly: the default (max(4, NumCPU)) could make
// workers queue for a connection in Go instead of contending in Postgres.
func workerPool(t *testing.T, appName string, maxConns int) *pgxpool.Pool {
	t.Helper()
	u, err := url.Parse(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatalf("parse DATABASE_URL: %v", err)
	}
	q := u.Query()
	q.Set("application_name", appName)
	q.Set("pool_max_conns", strconv.Itoa(maxConns))
	u.RawQuery = q.Encode()
	pool, err := db.Connect(context.Background(), u.String())
	if err != nil {
		t.Fatalf("connect worker pool: %v", err)
	}
	t.Cleanup(pool.Close) // a second Close is a no-op
	return pool
}

// deadlockCount reads this database's pg_stat_database.deadlocks. Each
// statement is its own transaction, so the stats snapshot is fresh.
func deadlockCount(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(context.Background(),
		`SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`).Scan(&n); err != nil {
		t.Fatalf("read pg_stat_database.deadlocks: %v", err)
	}
	return n
}

// closeAndWaitGone closes the worker pool and waits until its backends have
// left pg_stat_activity. Why: a backend reports its stats (including a
// deadlock it detected) to shared memory lazily, at idle with a minimum
// interval, but always before it exits. Waiting for the exit makes the
// deadlock delta read afterwards complete, instead of racing the flush.
func closeAndWaitGone(t *testing.T, pool, wp *pgxpool.Pool, appName string) {
	t.Helper()
	wp.Close()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var n int
		if err := pool.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity WHERE application_name = $1`, appName).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d worker backends still connected 10s after closing the pool", n)
		}
	}
}

// waitForLockWait polls until some backend is waiting on a lock while
// running a statement that matches like (SQL LIKE). It fails the test if
// none does within 5s: the interleaving the test is about did not happen.
func waitForLockWait(t *testing.T, pool *pgxpool.Pool, like, what string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(2 * time.Millisecond) {
		var n int
		if err := pool.QueryRow(context.Background(), `
			SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE $1`, like).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	t.Fatalf("%s never waited on a lock (no backend in a Lock wait running %q): the race was not staged", what, like)
}

// heldApply runs the worker's fence, apply and finish for one inbox row in a
// transaction the test commits itself, so its locks stay held while a real
// worker runs into them. It mirrors process (fence lock first, savepoint,
// fresh recorder and outbox writer, generation from replay_count) without the
// claim: the test owns the row, and the fence lock makes claim skip it.
type heldApply struct {
	t  *testing.T
	tx pgx.Tx
	id int64
}

func lockForApply(t *testing.T, pool *pgxpool.Pool, id int64) *heldApply {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Registered after dbtest.Pool's cleanups, so it runs before the final
	// Truncate (which would otherwise wait on this transaction's locks).
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	tag, err := tx.Exec(ctx, `SELECT 1 FROM inbox WHERE id = $1 AND status = 'pending' FOR NO KEY UPDATE`, id)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("lock inbox row %d: rows=%d err=%v", id, tag.RowsAffected(), err)
	}
	return &heldApply{t: t, tx: tx, id: id}
}

// apply never has to wait on the worker in these tests (the worker only ever
// holds locks that do not conflict with it), so it gets a deadline: a lock
// wait here means the lock order changed, and must fail, not hang the test.
func (h *heldApply) apply() {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var payload string
	var generation int
	if err := h.tx.QueryRow(ctx, `SELECT payload::text, replay_count FROM inbox WHERE id = $1`, h.id).
		Scan(&payload, &generation); err != nil {
		h.t.Fatalf("read inbox %d: %v", h.id, err)
	}
	var evt stripeevent.Event
	if err := json.Unmarshal([]byte(payload), &evt); err != nil {
		h.t.Fatal(err)
	}
	sp, err := h.tx.Begin(ctx)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := app.Apply(ctx, sp, changelog.NewApply(h.id, generation), outbox.NewWriter(h.id, generation),
		evt, app.Hooks{}); err != nil {
		h.t.Fatalf("held apply of %s: %v", evt.ID, err)
	}
	if err := sp.Commit(ctx); err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.tx.Exec(ctx, `
		UPDATE inbox SET status = 'done', attempts = attempts + 1, processed_at = now() WHERE id = $1`, h.id); err != nil {
		h.t.Fatal(err)
	}
}

func (h *heldApply) commit() {
	h.t.Helper()
	if err := h.tx.Commit(context.Background()); err != nil {
		h.t.Fatalf("commit held apply: %v", err)
	}
}

// processAsync runs one processOne in a goroutine (it is expected to block
// on a lock the test holds) and returns a channel with its result.
func processAsync(w *worker) <-chan error {
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		processed, err := w.processOne(ctx)
		if err == nil && !processed {
			err = fmt.Errorf("nothing processed")
		}
		done <- err
	}()
	return done
}

// pairer is the hot test's AfterGrant hook. It holds an invoice apply right
// after its grant insert until a second apply for the SAME customer arrives
// (or pairWait passes), then lets both go on to addCredits together. At that
// moment both transactions hold FOR KEY SHARE on the customer (the
// credit_grants foreign key) and neither holds the row lock yet: exactly the
// state in which FOR UPDATE would deadlock and an unlocked read-then-write
// would lose an update. The rendezvous count shows how often it happened.
type pairer struct {
	customerOf map[string]int // event id -> customer index; read-only during the run
	mu         sync.Mutex
	waiting    map[int]chan struct{}
	pairs      int
	alone      int // waited pairWait without a partner
}

const pairWait = 2 * time.Second

func (p *pairer) afterGrant(eventID string) error {
	k, ok := p.customerOf[eventID]
	if !ok {
		return nil
	}
	p.mu.Lock()
	if ch, ok := p.waiting[k]; ok {
		delete(p.waiting, k)
		p.pairs++
		p.mu.Unlock()
		close(ch)
		return nil
	}
	ch := make(chan struct{})
	p.waiting[k] = ch
	p.mu.Unlock()
	select {
	case <-ch:
	case <-time.After(pairWait):
		p.mu.Lock()
		if p.waiting[k] == ch { // else a partner took it just now: paired after all
			delete(p.waiting, k)
			p.alone++
		}
		p.mu.Unlock()
	}
	return nil
}

// lockSamples is what the sampler saw of the worker pool's lock waits.
type lockSamples struct {
	polls, withWait, maxAtOnce int
	queries                    map[string]int // statement prefix -> samples it was seen waiting
	err                        error
}

// startLockSampler polls pg_stat_activity for the worker pool's backends
// that wait on a lock, until the returned stop function is called. Polling
// can miss short waits; it is supporting evidence, the pairer is the proof.
func startLockSampler(pool *pgxpool.Pool, appName string) func() lockSamples {
	stop := make(chan struct{})
	done := make(chan lockSamples, 1)
	go func() {
		s := lockSamples{queries: map[string]int{}}
		defer func() { done <- s }()
		for {
			select {
			case <-stop:
				return
			default:
			}
			rows, err := pool.Query(context.Background(), `
				SELECT coalesce(wait_event, '') || ' ' || left(regexp_replace(query, '\s+', ' ', 'g'), 70) FROM pg_stat_activity
				WHERE application_name = $1 AND wait_event_type = 'Lock'`, appName)
			if err != nil {
				s.err = err
				return
			}
			n := 0
			for rows.Next() {
				var q string
				if err := rows.Scan(&q); err != nil {
					s.err = err
					rows.Close()
					return
				}
				s.queries[strings.TrimSpace(q)]++
				n++
			}
			rows.Close()
			s.polls++
			if n > 0 {
				s.withWait++
			}
			if n > s.maxAtOnce {
				s.maxAtOnce = n
			}
			time.Sleep(time.Millisecond)
		}
	}()
	return func() lockSamples { close(stop); return <-done }
}

// runUntilDrained is the worker main loop without signals and logging: it
// processes until nothing is pending, retrying when every pending row is
// leased by another worker or waiting out a retry backoff.
func runUntilDrained(ctx context.Context, w *worker) error {
	for {
		processed, err := w.processOne(ctx)
		if err != nil {
			return err
		}
		if processed {
			continue
		}
		var pending int
		if err := w.pool.QueryRow(ctx, `SELECT count(*) FROM inbox WHERE status = 'pending'`).Scan(&pending); err != nil {
			return err
		}
		if pending == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%d events still pending: %w", pending, ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func hotCustomer(k int) string { return fmt.Sprintf("cus_dbtest_hot_%d", k) }
func hotSub(k int) string      { return fmt.Sprintf("sub_dbtest_hot_%d", k) }

// hotSubHistory is one customer's subscription history, oldest first. Every
// status is different, so a wrong final row names the event that won.
var hotSubHistory = []struct{ typ, status string }{
	{"customer.subscription.created", "incomplete"},
	{"customer.subscription.updated", "trialing"},
	{"customer.subscription.updated", "active"},
	{"customer.subscription.updated", "past_due"},
	{"customer.subscription.deleted", "canceled"},
}

// TestDBConcurrentWorkersHotCustomer: 8 real workers start together on 40
// invoices for 2 customers plus 5 out-of-order subscription events per
// customer. Asserts every event done or stale exactly once, balance = the sum
// of the grants (no lost update), one outbox row per (event, kind), the full
// change_log check (chains, final state, counts, attribution) clean, the
// newest subscription event wins, and 0 deadlocks in pg_stat_database.
//
// Subscription events are inserted newest first and oldest last (claim takes
// the lowest id), with two adjacent pairs in the middle. The newest is
// applied early and the rest must come out stale: without the
// last_event_created guard the last commit (an old event) would win. Because
// they are claimed far apart they mostly apply one at a time: this checks the
// guard inside a concurrent run, not subscription lock contention
// (TestDBConcurrentSubscriptionInsertRace covers the insert race).
//
// Run with -count=20: the interleaving is not deterministic, the rendezvous
// count and the lock sampler are logged for every run.
func TestDBConcurrentWorkersHotCustomer(t *testing.T) {
	const (
		workers   = 8
		customers = 2
		invoices  = 40
		appName   = "rg_dbtest_hot"
	)
	pool := dbtest.Pool(t)
	ctx := context.Background()
	// The workers get their own deadline, far above a healthy run (well under
	// a second plus at most pairWait) but short enough that a run stuck in
	// deadlock retries (each 40P01 costs deadlock_timeout plus a backoff)
	// stops and the checks below still run with a live context.
	runCtx, cancelRun := context.WithTimeout(ctx, 30*time.Second)
	defer cancelRun()

	// Customers first, sequentially: an invoice for a missing customer would
	// only test the retry backoff.
	for k := 0; k < customers; k++ {
		dbtest.InsertEvent(t, pool, fmt.Sprintf("hot_cus_%d", k), "customer.created", dbtest.CustomerObject(hotCustomer(k)))
	}
	processN(t, newTestWorker(pool), customers)

	customerOf := map[string]int{}
	wantBalance := make([]int64, customers)
	subEventID := func(k, j int) string { return fmt.Sprintf("%shot_sub_%d_%d", dbtest.EventPrefix, k, j) }
	insertSubs := func(js ...int) {
		for _, j := range js {
			for k := 0; k < customers; k++ {
				h := hotSubHistory[j]
				dbtest.InsertEventAt(t, pool, strings.TrimPrefix(subEventID(k, j), dbtest.EventPrefix), h.typ,
					dbtest.DefaultCreated+100+int64(j), dbtest.SubscriptionObject(hotSub(k), hotCustomer(k), h.status))
			}
		}
	}
	newest := len(hotSubHistory) - 1
	insertSubs(newest)
	for i := 0; i < invoices; i++ {
		if i == invoices/2 {
			insertSubs(3, 2)
		}
		k := i % customers
		amount := int64(i+1) * 100 // credits i+1, all different
		suffix := fmt.Sprintf("hot_inv_%02d", i)
		dbtest.InsertEvent(t, pool, suffix, "invoice.paid",
			dbtest.InvoiceObject(fmt.Sprintf("in_dbtest_hot_%02d", i), hotCustomer(k), amount))
		customerOf[dbtest.EventPrefix+suffix] = k
		wantBalance[k] += amount / 100
	}
	insertSubs(1, 0)

	deadlocksBefore := deadlockCount(t, pool)
	wp := workerPool(t, appName, 2*workers)
	pr := &pairer{customerOf: customerOf, waiting: map[int]chan struct{}{}}
	stopSampler := startLockSampler(pool, appName)
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for n := 0; n < workers; n++ {
		// A lease far above the run time: lease expiry is fence_db_test's
		// subject, this test is about hot rows.
		w := &worker{pool: wp, lease: time.Minute, hooks: app.Hooks{AfterGrant: pr.afterGrant}}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- runUntilDrained(runCtx, w)
		}()
	}
	began := time.Now()
	close(start)
	wg.Wait()
	elapsed := time.Since(began)
	samples := stopSampler()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("worker: %v", err)
		}
	}
	closeAndWaitGone(t, pool, wp, appName)
	deadlocks := deadlockCount(t, pool) - deadlocksBefore

	// Statuses: exactly one terminal status per event, and how many needed a retry.
	rows, err := pool.Query(ctx, `SELECT event_id, event_type, status, attempts FROM inbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	var done, stale, retried int
	for rows.Next() {
		var id, typ, st string
		var attempts int
		if err := rows.Scan(&id, &typ, &st, &attempts); err != nil {
			t.Fatal(err)
		}
		status[id] = st
		if attempts > 1 {
			retried++
		}
		switch {
		case st == "done":
			done++
		case st == "stale" && strings.HasPrefix(typ, "customer.subscription."):
			stale++
		default:
			t.Errorf("%s (%s): status %s after %d attempts, want done (or stale for a subscription event)", id, typ, st, attempts)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()

	t.Logf("hot: %d workers, %v, rendezvous %d (alone %d), sampler %d/%d polls saw lock waits (max %d at once) %v, "+
		"done %d stale %d retried %d, deadlocks delta %d",
		workers, elapsed.Round(time.Millisecond), pr.pairs, pr.alone, samples.withWait, samples.polls,
		samples.maxAtOnce, samples.queries, done, stale, retried, deadlocks)
	if samples.err != nil {
		t.Errorf("lock sampler: %v", samples.err)
	}

	if deadlocks != 0 {
		t.Errorf("pg_stat_database.deadlocks rose by %d during the run, want 0", deadlocks)
	}
	// Contention: every rendezvous is two transactions on one customer, both
	// past the grant insert, neither holding the row lock. 20 invoices per
	// customer allow at most 10 per customer; requiring half of the 20 keeps
	// a slow machine from failing while still proving the overlap is routine.
	if pr.pairs < invoices/4 {
		t.Errorf("only %d same-customer rendezvous (want >= %d): the workers did not contend", pr.pairs, invoices/4)
	}
	// And Postgres saw a worker actually wait on a customer row. Polling can
	// miss a wait, but with 20 rendezvous it has seen over a hundred samples
	// per run on the dev machine (counts in the log line above), so one is a
	// safe floor. Samples are keyed "<wait_event> <query>".
	customerWaits := 0
	for q, n := range samples.queries {
		if strings.Contains(q, "customers") {
			customerWaits += n
		}
	}
	if customerWaits == 0 {
		t.Errorf("the lock sampler never saw a worker wait on a customers statement: %v", samples.queries)
	}

	// Balance = sum of grants = what the 20 invoices pay, per customer.
	for k := 0; k < customers; k++ {
		var balance, sum int64
		var grants int
		if err := pool.QueryRow(ctx, `
			SELECT c.credit_balance, COALESCE(sum(g.amount), 0), count(g.id)
			FROM customers c LEFT JOIN credit_grants g ON g.customer_id = c.id
			WHERE c.stripe_customer_id = $1 GROUP BY c.id`, hotCustomer(k)).Scan(&balance, &sum, &grants); err != nil {
			t.Fatal(err)
		}
		if balance != sum || sum != wantBalance[k] || grants != invoices/customers {
			t.Errorf("%s: balance %d, sum of %d grants %d; want balance = sum = %d over %d grants (lost update?)",
				hotCustomer(k), balance, grants, sum, wantBalance[k], invoices/customers)
		}

		// The newest subscription event wins, whatever the commit order.
		var subStatus, lastEvent string
		if err := pool.QueryRow(ctx, `SELECT status, last_event_id FROM subscriptions WHERE stripe_subscription_id = $1`,
			hotSub(k)).Scan(&subStatus, &lastEvent); err != nil {
			t.Fatal(err)
		}
		if want := hotSubHistory[newest].status; subStatus != want || lastEvent != subEventID(k, newest) {
			t.Errorf("%s: status %s from %s, want %s from %s (an older event overwrote the newest)",
				hotSub(k), subStatus, lastEvent, want, subEventID(k, newest))
		}
		if st := status[subEventID(k, newest)]; st != "done" {
			t.Errorf("newest event %s: status %s, want done", subEventID(k, newest), st)
		}
	}

	// Outbox: one row per (event, kind) for each done event, none otherwise.
	wantKind := map[string]string{
		"customer.created": outbox.KindWelcomeEmail, "invoice.paid": outbox.KindReceiptEmail,
		"customer.subscription.created": outbox.KindSubscriptionNotice,
		"customer.subscription.updated": outbox.KindSubscriptionNotice,
		"customer.subscription.deleted": outbox.KindSubscriptionNotice,
	}
	orows, err := pool.Query(ctx, `
		SELECT i.event_id, i.event_type, i.status, COALESCE(array_agg(o.kind ORDER BY o.kind) FILTER (WHERE o.id IS NOT NULL), '{}')
		FROM inbox i LEFT JOIN outbox o ON o.inbox_id = i.id
		GROUP BY i.id ORDER BY i.id`)
	if err != nil {
		t.Fatal(err)
	}
	for orows.Next() {
		var id, typ, st string
		var kinds []string
		if err := orows.Scan(&id, &typ, &st, &kinds); err != nil {
			t.Fatal(err)
		}
		var want []string
		if st == "done" {
			want = []string{wantKind[typ]}
		}
		if fmt.Sprint(kinds) != fmt.Sprint(want) {
			t.Errorf("%s (%s, %s): outbox kinds %v, want %v", id, typ, st, kinds, want)
		}
	}
	if err := orows.Err(); err != nil {
		t.Fatal(err)
	}
	orows.Close()

	// change_log: every row's chain (checkChain), its final state, and each
	// event's rows (count and attribution), with the chaos harness's checker.
	v, err := sim.CheckChangeLogPrefixes(ctx, pool, dbtest.EventPrefix+"hot_", "cus_dbtest_hot_", "sub_dbtest_hot_")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range v {
		t.Errorf("change_log violation: %+v", x)
	}
}

// TestDBConcurrentSubscriptionInsertRace stages the race classifyUpsert's
// ErrConcurrentInsert branch exists for, with explicit transaction control:
//
//  1. A (held open) inserts subscription S for event e1.
//  2. The real worker processes e2 for S: its locked pre-read finds nothing
//     (A's row is not visible yet), and its upsert then waits on A's insert.
//  3. A commits. The worker's upsert now hits the conflict and updates a row
//     its pre-read never saw: no before image, so the apply must fail with
//     ErrConcurrentInsert and leave no change_log or outbox rows.
//  4. The retry pre-reads the row and logs a proper update.
//
// change_log for S must read insert (e1) then update (e2), and chain.
func TestDBConcurrentSubscriptionInsertRace(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	w := newTestWorker(pool)
	dbtest.InsertEvent(t, pool, "race_cus", "customer.created", dbtest.CustomerObject("cus_dbtest_race_0"))
	processN(t, w, 1)
	e1 := dbtest.InsertEventAt(t, pool, "race_sub_1", "customer.subscription.created", dbtest.DefaultCreated+1,
		dbtest.SubscriptionObject("sub_dbtest_race_0", "cus_dbtest_race_0", "trialing"))
	e2 := dbtest.InsertEventAt(t, pool, "race_sub_2", "customer.subscription.updated", dbtest.DefaultCreated+2,
		dbtest.SubscriptionObject("sub_dbtest_race_0", "cus_dbtest_race_0", "active"))

	a := lockForApply(t, pool, e1) // also makes the worker's claim skip e1
	a.apply()
	workerDone := processAsync(w)
	waitForLockWait(t, pool, "%INSERT INTO subscriptions%", "the worker's upsert of e2")
	a.commit()
	if err := <-workerDone; err != nil {
		t.Fatalf("worker on e2: %v", err)
	}

	r := dbtest.ReadRow(t, pool, e2)
	if r.Status != "pending" || r.Attempts != 1 || !strings.Contains(r.LastErr, app.ErrConcurrentInsert.Error()) {
		t.Fatalf("e2 after the race: %+v, want pending, 1 attempt, last_error %q", r, app.ErrConcurrentInsert.Error())
	}
	if cl := dbtest.ChangeLog(t, pool, e2); len(cl) != 0 {
		t.Fatalf("e2's failed apply left %d change_log rows: %+v", len(cl), cl)
	}
	for _, o := range dbtest.Outbox(t, pool) {
		if o.InboxID == e2 {
			t.Fatalf("e2's failed apply left an outbox row: %+v", o)
		}
	}

	dbtest.ExpireLease(t, pool, e2) // instead of sleeping out the 1s retry backoff
	processN(t, w, 1)
	wantStatus(t, pool, e2, "done")

	rows, err := pool.Query(ctx, `
		SELECT cl.inbox_id, cl.op FROM change_log cl JOIN subscriptions s ON s.id = cl.row_id
		WHERE cl.table_name = 'subscriptions' AND s.stripe_subscription_id = 'sub_dbtest_race_0' ORDER BY cl.id`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var inbox int64
		var op string
		if err := rows.Scan(&inbox, &op); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d:%s", inbox, op))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{fmt.Sprintf("%d:insert", e1), fmt.Sprintf("%d:update", e2)}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("subscription change_log (inbox:op) %v, want %v", got, want)
	}
	v, err := sim.CheckChangeLogPrefixes(ctx, pool, dbtest.EventPrefix+"race_", "cus_dbtest_race_", "sub_dbtest_race_")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range v {
		t.Errorf("change_log violation: %+v", x)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status FROM subscriptions WHERE stripe_subscription_id = 'sub_dbtest_race_0'`).
		Scan(&status); err != nil || status != "active" {
		t.Fatalf("subscription status %q (%v), want active (e2 is newer)", status, err)
	}
}

// TestDBChainIdOrderMatchesCommitOrder: change_log chains are ordered by id
// (internal/sim checkChains), which is only right if, for one row, id order
// is commit order. It is, because a row's entry is inserted after its row
// lock is taken, and the lock is held to commit. Staged so that the
// transaction that STARTED first commits second:
//
//  1. the real worker applies invoice 2 up to its grant (grant entry gW) and
//     pauses in AfterGrant;
//  2. A (held open) applies invoice 1 fully: customer lock, entry cA;
//  3. the worker resumes and waits for the customer lock (observed);
//  4. A commits; the worker gets the lock and logs cW.
//
// Want gW < cA < cW, cW's before image = cA's after image, and a clean chain.
func TestDBChainIdOrderMatchesCommitOrder(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	w := newTestWorker(pool)
	dbtest.InsertEvent(t, pool, "order_cus", "customer.created", dbtest.CustomerObject("cus_dbtest_order_0"))
	processN(t, w, 1)
	inv1 := dbtest.InsertEvent(t, pool, "order_inv_1", "invoice.paid", dbtest.InvoiceObject("in_dbtest_order_1", "cus_dbtest_order_0", 2000))
	inv2 := dbtest.InsertEvent(t, pool, "order_inv_2", "invoice.paid", dbtest.InvoiceObject("in_dbtest_order_2", "cus_dbtest_order_0", 3000))

	a := lockForApply(t, pool, inv1) // the worker's claim skips inv1 and takes inv2
	granted, release := make(chan struct{}), make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	// If the test fails while the worker is paused, let it go before the held
	// transaction is rolled back and the tables are truncated (cleanups run
	// last-in first-out), so nothing waits on a goroutine that never returns.
	t.Cleanup(releaseOnce)
	w.hooks = app.Hooks{AfterGrant: func(string) error { close(granted); <-release; return nil }}
	workerDone := processAsync(w)
	select {
	case <-granted:
	case err := <-workerDone:
		t.Fatalf("worker finished before its grant hook: %v", err)
	}
	a.apply()
	releaseOnce()
	// Any customers statement: the locked pre-read, or (if that lock were
	// missing) the UPDATE itself, so the lost-update mutation is judged by
	// the balance below rather than by this wait.
	waitForLockWait(t, pool, "%customers%", "the worker's balance update for invoice 2")
	a.commit()
	if err := <-workerDone; err != nil {
		t.Fatalf("worker on invoice 2: %v", err)
	}
	wantStatus(t, pool, inv2, "done")

	wl, al := dbtest.ChangeLog(t, pool, inv2), dbtest.ChangeLog(t, pool, inv1)
	if len(wl) != 2 || len(al) != 2 {
		t.Fatalf("change_log rows: worker %d, held %d; want 2 each", len(wl), len(al))
	}
	gW, cA, cW := wl[0], al[1], wl[1]
	if gW.Table != "credit_grants" || cA.Table != "customers" || cW.Table != "customers" {
		t.Fatalf("unexpected tables: %s %s %s", gW.Table, cA.Table, cW.Table)
	}
	if !(gW.ID < cA.ID && cA.ID < cW.ID) {
		t.Fatalf("ids grant(worker) %d, customer(held) %d, customer(worker) %d; want strictly increasing "+
			"(the transaction that waited for the row lock must log after the one that held it)", gW.ID, cA.ID, cW.ID)
	}
	if cW.Before["credit_balance"] != cA.After["credit_balance"] || cW.After["credit_balance"] != json.Number("50") {
		t.Fatalf("balance chain: held %v -> %v, worker %v -> %v; want the worker to start from 20 and end at 50",
			cA.Before["credit_balance"], cA.After["credit_balance"], cW.Before["credit_balance"], cW.After["credit_balance"])
	}
	v, err := sim.CheckChangeLogPrefixes(ctx, pool, dbtest.EventPrefix+"order_", "cus_dbtest_order_", "sub_dbtest_order_")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range v {
		t.Errorf("change_log violation: %+v", x)
	}
}
