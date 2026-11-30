package main

// Relay integration tests against a real Postgres and an httptest consumer
// (internal/sink, SYNTHETIC). Skipping, truncation and the safety rules are
// documented in internal/dbtest; run them through `dev.ps1 db-test`.
//
// Most tests call claim / deliver / processOne directly, so a "stalled relay"
// is simply a claim whose deliver runs after another relay re-claimed the
// row; no sleeps, no timing.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/db"
	"github.com/Deepak1365/relayguard/internal/dbtest"
	"github.com/Deepak1365/relayguard/internal/fault"
	"github.com/Deepak1365/relayguard/internal/outbox"
	"github.com/Deepak1365/relayguard/internal/sink"
)

const (
	testLease       = 10 * time.Second
	testSendTimeout = 2 * time.Second
)

// newTestRelay has a nil fault injector (faults off), so the FAULT_*
// environment of whoever runs the tests cannot crash them.
func newTestRelay(pool *pgxpool.Pool, sinkURL string) *relay {
	return newRelay(pool, nil, settings{sinkURL: sinkURL, lease: testLease, sendTimeout: testSendTimeout})
}

// newSink starts an httptest server around a fresh sink.
func newSink(t *testing.T, cfg sink.Config) (*sink.Sink, *httptest.Server) {
	t.Helper()
	s := sink.New(cfg)
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, srv
}

// statusServer answers every request with code.
func statusServer(t *testing.T, code int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "test answer", code)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// enqueue stores a customer.created inbox row and one welcome_email outbox
// message for it through the real outbox.Writer, committed, and returns the
// outbox row id and its key.
func enqueue(t *testing.T, pool *pgxpool.Pool, suffix string) (int64, string) {
	t.Helper()
	ctx := context.Background()
	inboxID := dbtest.InsertEvent(t, pool, suffix, "customer.created", dbtest.CustomerObject("cus_dbtest_"+suffix))
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	eventID := dbtest.EventPrefix + suffix
	if err := outbox.NewWriter(inboxID, 0).Enqueue(ctx, tx, outbox.KindWelcomeEmail, eventID,
		map[string]any{"to": suffix + "@example.test", "customer_id": "cus_dbtest_" + suffix}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := pool.QueryRow(ctx, `SELECT id FROM outbox WHERE inbox_id = $1`, inboxID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id, outbox.IdempotencyKey(eventID, outbox.KindWelcomeEmail)
}

type outboxState struct {
	Status    string
	Attempts  int
	LastErr   string
	Sent      bool
	LeaseLeft float64 // seconds until next_attempt_at (negative if past)
	NextAt    time.Time
	Payload   string
}

func readOutbox(t *testing.T, pool *pgxpool.Pool, id int64) outboxState {
	t.Helper()
	var s outboxState
	if err := pool.QueryRow(context.Background(), `
		SELECT status, attempts, COALESCE(last_error, ''), sent_at IS NOT NULL,
		       extract(epoch FROM next_attempt_at - now())::float8, next_attempt_at, payload::text
		FROM outbox WHERE id = $1`, id).
		Scan(&s.Status, &s.Attempts, &s.LastErr, &s.Sent, &s.LeaseLeft, &s.NextAt, &s.Payload); err != nil {
		t.Fatalf("read outbox row %d: %v", id, err)
	}
	return s
}

// expireOutboxLease simulates a relay's lease running out (it stalled or
// died) without sleeping.
func expireOutboxLease(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE outbox SET next_attempt_at = now() - interval '1 second' WHERE id = $1`, id); err != nil {
		t.Fatalf("expire outbox lease: %v", err)
	}
}

func setOutboxAttempts(t *testing.T, pool *pgxpool.Pool, id int64, n int) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE outbox SET attempts = $2, next_attempt_at = now() - interval '1 second' WHERE id = $1`, id, n); err != nil {
		t.Fatalf("set outbox attempts: %v", err)
	}
}

func mustProcess(t *testing.T, r *relay, want bool) {
	t.Helper()
	processed, err := r.processOne(context.Background())
	if err != nil || processed != want {
		t.Fatalf("processOne: processed=%v err=%v, want processed=%v", processed, err, want)
	}
}

func mustClaim(t *testing.T, r *relay) claimed {
	t.Helper()
	c, ok, err := r.claim(context.Background())
	if err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	return c
}

// A cancelled row (undo withdrew it before any claim) is never claimed, and
// nothing reaches the consumer. A pending twin proves the relay was running.
func TestDBRelayNeverClaimsCancelled(t *testing.T) {
	pool := dbtest.Pool(t)
	s, srv := newSink(t, sink.Config{})
	cancelled, _ := enqueue(t, pool, "rnc_1")
	twin, _ := enqueue(t, pool, "rnc_2")
	if _, err := pool.Exec(context.Background(), `UPDATE outbox SET status = 'cancelled' WHERE id = $1`, cancelled); err != nil {
		t.Fatal(err)
	}
	r := newTestRelay(pool, srv.URL)

	mustProcess(t, r, true) // the twin
	mustProcess(t, r, false)
	if st := readOutbox(t, pool, twin); st.Status != "sent" {
		t.Fatalf("twin: %+v, want sent", st)
	}
	if st := readOutbox(t, pool, cancelled); st.Status != "cancelled" || st.Attempts != 0 || st.Sent {
		t.Fatalf("cancelled row: %+v, want untouched", st)
	}
	if n := len(s.Snapshot().Deliveries); n != 1 {
		t.Fatalf("deliveries %d, want 1 (the twin only)", n)
	}
}

// An undo_notice travels like any message: header key = stored key, body =
// stored payload, attributed to (event, undo_notice).
func TestDBRelaySendsUndoNotice(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	s, srv := newSink(t, sink.Config{})
	origID, origKey := enqueue(t, pool, "rsu_1")
	var row outbox.Row
	if err := pool.QueryRow(ctx, `
		SELECT id, inbox_id, generation, kind, idempotency_key, payload::text FROM outbox WHERE id = $1`, origID).
		Scan(&row.ID, &row.InboxID, &row.Generation, &row.Kind, &row.IdempotencyKey, &row.Payload); err != nil {
		t.Fatal(err)
	}
	r := newTestRelay(pool, srv.URL)
	mustProcess(t, r, true) // the original is delivered first
	eventID := dbtest.EventPrefix + "rsu_1"
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := outbox.NewWriter(row.InboxID, 0).EnqueueRetraction(ctx, tx, eventID, row); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var undoID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM outbox WHERE kind = 'undo_notice'`).Scan(&undoID); err != nil {
		t.Fatal(err)
	}

	mustProcess(t, r, true)
	st := readOutbox(t, pool, undoID)
	if st.Status != "sent" || !st.Sent || st.Attempts != 1 {
		t.Fatalf("undo_notice row: %+v, want sent after 1 attempt", st)
	}
	snap := s.Snapshot()
	if len(snap.Deliveries) != 2 || len(snap.Effects) != 2 {
		t.Fatalf("sink: %d deliveries %d effects, want 2 2", len(snap.Deliveries), len(snap.Effects))
	}
	d := snap.Deliveries[1]
	if d.Key != outbox.IdempotencyKey(eventID, outbox.KindUndoNotice) || string(d.Body) != st.Payload {
		t.Fatalf("delivery key %q body %s, want the undo_notice key and stored body %s", d.Key, d.Body, st.Payload)
	}
	if d.EventID != eventID || d.Kind != outbox.KindUndoNotice {
		t.Fatalf("delivery attributed to %s/%s", d.EventID, d.Kind)
	}
	if !strings.Contains(string(d.Body), origKey) {
		t.Fatalf("body %s does not name the retracted key %s", d.Body, origKey)
	}
}

func TestDBRelaySendsAndMarksSent(t *testing.T) {
	pool := dbtest.Pool(t)
	s, srv := newSink(t, sink.Config{})
	id, key := enqueue(t, pool, "rs_1")
	r := newTestRelay(pool, srv.URL)

	mustProcess(t, r, true)
	st := readOutbox(t, pool, id)
	if st.Status != "sent" || !st.Sent || st.Attempts != 1 || st.LastErr != "" {
		t.Fatalf("outbox row: %+v, want sent with sent_at, 1 attempt, no error", st)
	}
	snap := s.Snapshot()
	if len(snap.Deliveries) != 1 || len(snap.Effects) != 1 {
		t.Fatalf("sink: %d deliveries %d effects, want 1 1", len(snap.Deliveries), len(snap.Effects))
	}
	d := snap.Deliveries[0]
	// The stored payload's bytes, unchanged, under the stored key.
	if d.Key != key || string(d.Body) != st.Payload {
		t.Fatalf("delivery key %q body %s, want key %q body %s", d.Key, d.Body, key, st.Payload)
	}
	if d.EventID != dbtest.EventPrefix+"rs_1" || d.Kind != outbox.KindWelcomeEmail {
		t.Fatalf("delivery attributed to %s/%s", d.EventID, d.Kind)
	}

	// A sent row is never claimed again.
	mustProcess(t, r, false)
	if n := len(s.Snapshot().Deliveries); n != 1 {
		t.Fatalf("deliveries after a second poll: %d, want 1", n)
	}
}

// A 503 schedules a retry with backoff (replacing the lease) and records the
// error; nothing is marked sent. The retry then delivers.
func TestDBRelayRetryOn503(t *testing.T) {
	pool := dbtest.Pool(t)
	s, srv := newSink(t, sink.Config{FailRate: 1, Seed: 1})
	id, _ := enqueue(t, pool, "r503_1")
	r := newTestRelay(pool, srv.URL)

	mustProcess(t, r, true)
	st := readOutbox(t, pool, id)
	if st.Status != "pending" || st.Sent || st.Attempts != 1 || !strings.Contains(st.LastErr, "503") {
		t.Fatalf("after the 503: %+v, want pending, not sent, 1 attempt, a 503 error", st)
	}
	// backoff(1) = 1s, far below the 10s lease: the retry time replaced it.
	if st.LeaseLeft < 0.5 || st.LeaseLeft > 1.5 {
		t.Fatalf("next attempt in %.2fs, want about 1s (backoff, not the %s lease)", st.LeaseLeft, testLease)
	}
	if snap := s.Snapshot(); snap.InjectedFailures != 1 || len(snap.Deliveries) != 0 {
		t.Fatalf("sink: %+v, want 1 injected failure", snap)
	}

	s.Reset(sink.Config{})
	expireOutboxLease(t, pool, id)
	mustProcess(t, r, true)
	if st := readOutbox(t, pool, id); st.Status != "sent" || st.Attempts != 2 {
		t.Fatalf("after the retry: %+v, want sent at attempt 2", st)
	}
	if snap := s.Snapshot(); len(snap.Deliveries) != 1 || len(snap.Effects) != 1 {
		t.Fatalf("sink after the retry: %d deliveries %d effects", len(snap.Deliveries), len(snap.Effects))
	}
}

// Eight retryable failures in a row: pending after each of the first seven,
// dead after the eighth, and never claimed again.
func TestDBRelayDeadAfterMaxAttempts(t *testing.T) {
	pool := dbtest.Pool(t)
	s, srv := newSink(t, sink.Config{FailRate: 1, Seed: 1})
	id, _ := enqueue(t, pool, "rmax_1")
	r := newTestRelay(pool, srv.URL)

	for i := 1; i <= maxAttempts; i++ {
		mustProcess(t, r, true)
		st := readOutbox(t, pool, id)
		want := "pending"
		if i == maxAttempts {
			want = "dead"
		}
		if st.Status != want || st.Attempts != i || st.Sent {
			t.Fatalf("after attempt %d: %+v, want %s with %d attempts", i, st, want, i)
		}
		expireOutboxLease(t, pool, id)
	}
	if st := readOutbox(t, pool, id); !strings.Contains(st.LastErr, "503") {
		t.Fatalf("dead row last_error %q, want the 503", st.LastErr)
	}
	mustProcess(t, r, false)
	if n := s.Snapshot().InjectedFailures; n != maxAttempts {
		t.Fatalf("sink saw %d requests, want %d", n, maxAttempts)
	}
}

// 4xx other than 409/429 are permanent: dead after ONE attempt. 409 and 429
// are retried. 422 comes from the real sink: the key was already used with a
// different body.
func TestDBRelayPermanent4xxDead(t *testing.T) {
	for _, c := range []struct {
		code int
		want string
	}{
		{http.StatusBadRequest, "dead"},
		{http.StatusNotFound, "dead"},
		{http.StatusConflict, "pending"},
		{http.StatusTooManyRequests, "pending"},
	} {
		t.Run(http.StatusText(c.code), func(t *testing.T) {
			pool := dbtest.Pool(t)
			id, _ := enqueue(t, pool, "r4xx_1")
			mustProcess(t, newTestRelay(pool, statusServer(t, c.code).URL), true)
			st := readOutbox(t, pool, id)
			if st.Status != c.want || st.Attempts != 1 || st.Sent {
				t.Fatalf("after %d: %+v, want %s after 1 attempt", c.code, st, c.want)
			}
			if c.want == "dead" && !strings.HasPrefix(st.LastErr, "permanent: ") {
				t.Fatalf("last_error %q, want a permanent error", st.LastErr)
			}
		})
	}

	t.Run("sink conflict 422", func(t *testing.T) {
		pool := dbtest.Pool(t)
		s, srv := newSink(t, sink.Config{})
		id, key := enqueue(t, pool, "r422_1")
		// Someone already used this key with another body.
		req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(`{"other":true}`))
		req.Header.Set(outbox.HeaderIdempotencyKey, key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()

		mustProcess(t, newTestRelay(pool, srv.URL), true)
		st := readOutbox(t, pool, id)
		if st.Status != "dead" || st.Attempts != 1 || !strings.Contains(st.LastErr, "422") {
			t.Fatalf("after the conflict: %+v, want dead after 1 attempt with a 422", st)
		}
		if snap := s.Snapshot(); len(snap.Conflicts) != 1 || len(snap.Effects) != 1 {
			t.Fatalf("sink: %d conflicts %d effects, want 1 1", len(snap.Conflicts), len(snap.Effects))
		}
	})
}

// A send that outlasts RELAY_SEND_TIMEOUT is a retryable failure.
func TestDBRelayTimeoutRetries(t *testing.T) {
	pool := dbtest.Pool(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) }) // runs before srv.Close (LIFO)
	id, _ := enqueue(t, pool, "rto_1")
	r := newRelay(pool, nil, settings{sinkURL: srv.URL, lease: testLease, sendTimeout: 200 * time.Millisecond})

	start := time.Now()
	mustProcess(t, r, true)
	if el := time.Since(start); el > 3*time.Second {
		t.Fatalf("processOne took %s with a 200ms send timeout", el)
	}
	st := readOutbox(t, pool, id)
	if st.Status != "pending" || st.Attempts != 1 || !strings.Contains(st.LastErr, "deadline exceeded") {
		t.Fatalf("after the timeout: %+v, want pending, 1 attempt, a deadline error", st)
	}
	// *url.Error would repeat the sink URL here; a real one may hold credentials.
	if strings.Contains(st.LastErr, srv.URL) {
		t.Fatalf("last_error %q contains the sink URL", st.LastErr)
	}
}

// While the HTTP request is in flight, the relay holds no row lock and no
// open transaction: the consumer's handler can lock the row with NOWAIT, and
// no other session holds any lock on the outbox table (an open transaction
// that had read or written outbox would).
func TestDBRelayHoldsNoLockDuringSend(t *testing.T) {
	pool := dbtest.Pool(t)
	id, _ := enqueue(t, pool, "rlk_1")
	checked := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.Background()
		checked <- func() error {
			tx, err := pool.Begin(ctx)
			if err != nil {
				return err
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, `SELECT id FROM outbox WHERE id = $1 FOR UPDATE NOWAIT`, id); err != nil {
				return errors.New("row is locked during the send: " + err.Error())
			}
			var others int
			if err := tx.QueryRow(ctx, `
				SELECT count(*) FROM pg_locks
				WHERE relation = 'outbox'::regclass AND pid <> pg_backend_pid()`).Scan(&others); err != nil {
				return err
			}
			if others != 0 {
				return errors.New("another session holds a lock on outbox during the send")
			}
			return nil
		}()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	mustProcess(t, newTestRelay(pool, srv.URL), true)
	select {
	case err := <-checked:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("the consumer was never called")
	}
	if st := readOutbox(t, pool, id); st.Status != "sent" {
		t.Fatalf("row %+v, want sent", st)
	}
}

// Child-process switches for TestDBRelayCrashAfterSendResendsSameKey.
const (
	crashChildVar   = "RELAYGUARD_RELAY_CRASH_CHILD"
	crashSinkURLVar = "RELAYGUARD_RELAY_CRASH_SINK_URL"
)

// The key case: the consumer got the message and answered 200, then the relay
// crashed before recording it (after_send). The row is still pending; the
// next claim resends the SAME bytes with the SAME key, and the consumer
// absorbs it: 2 raw deliveries, 1 effect, row sent at attempt 2.
func TestDBRelayCrashAfterSendResendsSameKey(t *testing.T) {
	if os.Getenv(crashChildVar) == "1" {
		pool, err := db.Connect(context.Background(), os.Getenv("DATABASE_URL"))
		if err != nil {
			t.Fatalf("child connect: %v", err)
		}
		r := newRelay(pool, fault.Always("after_send"),
			settings{sinkURL: os.Getenv(crashSinkURLVar), lease: testLease, sendTimeout: testSendTimeout})
		processed, err := r.processOne(context.Background())
		t.Fatalf("child survived the after_send fault: processed=%v err=%v", processed, err)
	}
	pool := dbtest.Pool(t)
	s, srv := newSink(t, sink.Config{})
	id, key := enqueue(t, pool, "rcr_1")

	cmd := exec.Command(os.Args[0], "-test.run=^TestDBRelayCrashAfterSendResendsSameKey$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), crashChildVar+"=1", crashSinkURLVar+"="+srv.URL)
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("child: err=%v, want a non-zero exit; output:\n%s", err, out)
	}
	// A failing child test also exits non-zero; the fault's log line shows the
	// exit was the injected crash.
	if !strings.Contains(string(out), "FAULT: crashing at after_send") {
		t.Fatalf("child exited (%v) without the injected crash; output:\n%s", err, out)
	}

	if snap := s.Snapshot(); len(snap.Deliveries) != 1 || len(snap.Effects) != 1 {
		t.Fatalf("sink after the crash: %d deliveries %d effects, want 1 1 (the child did send)",
			len(snap.Deliveries), len(snap.Effects))
	}
	if st := readOutbox(t, pool, id); st.Status != "pending" || st.Attempts != 1 {
		t.Fatalf("row after the crash: %+v, want pending with 1 attempt (outcome never recorded)", st)
	}

	expireOutboxLease(t, pool, id)
	mustProcess(t, newTestRelay(pool, srv.URL), true)
	if st := readOutbox(t, pool, id); st.Status != "sent" || st.Attempts != 2 {
		t.Fatalf("row after the resend: %+v, want sent at attempt 2", st)
	}
	snap := s.Snapshot()
	if len(snap.Deliveries) != 2 || len(snap.Effects) != 1 {
		t.Fatalf("sink: %d raw deliveries %d effects, want 2 1", len(snap.Deliveries), len(snap.Effects))
	}
	for i, d := range snap.Deliveries {
		if d.Key != key {
			t.Fatalf("delivery %d key %q, want the stored key %q", i+1, d.Key, key)
		}
	}
	if snap.Deliveries[1].Outcome != sink.OutcomeReplayed || string(snap.Deliveries[0].Body) != string(snap.Deliveries[1].Body) {
		t.Fatalf("resend: outcome %s, bodies equal %v; want a replay of identical bytes",
			snap.Deliveries[1].Outcome, string(snap.Deliveries[0].Body) == string(snap.Deliveries[1].Body))
	}
}

// A relay whose lease expired (another relay re-claimed the row) must not
// record its failure: not a retry (that would overwrite the newer claim's
// lease) and not dead (the newer claim may be delivering successfully).
func TestDBRelayStaleFailureFenced(t *testing.T) {
	pool := dbtest.Pool(t)
	s, okSrv := newSink(t, sink.Config{})
	id, _ := enqueue(t, pool, "rsf_1")
	stale503 := newTestRelay(pool, statusServer(t, http.StatusServiceUnavailable).URL)
	stale400 := newTestRelay(pool, statusServer(t, http.StatusBadRequest).URL)
	current := newTestRelay(pool, okSrv.URL)

	old := mustClaim(t, stale503)
	expireOutboxLease(t, pool, id)
	cur := mustClaim(t, current)
	before := readOutbox(t, pool, id)
	if before.Attempts != 2 || cur.attempts != 2 || old.attempts != 1 {
		t.Fatalf("claims: old %d current %d row %d, want 1 2 2", old.attempts, cur.attempts, before.Attempts)
	}

	for name, r := range map[string]*relay{"503 (retry)": stale503, "400 (permanent)": stale400} {
		if err := r.deliver(context.Background(), old); err != nil {
			t.Fatalf("stale %s deliver: %v", name, err)
		}
		st := readOutbox(t, pool, id)
		if st.Status != "pending" || st.Attempts != 2 || st.LastErr != "" || !st.NextAt.Equal(before.NextAt) {
			t.Fatalf("after the stale %s failure: %+v, want the newer claim's row untouched (next_attempt_at %s)",
				name, st, before.NextAt)
		}
	}

	if err := current.deliver(context.Background(), cur); err != nil {
		t.Fatal(err)
	}
	if st := readOutbox(t, pool, id); st.Status != "sent" {
		t.Fatalf("after the current claim's delivery: %+v, want sent", st)
	}
	if n := len(s.Snapshot().Effects); n != 1 {
		t.Fatalf("effects %d, want 1", n)
	}
}

// The other half of the fencing decision: a stale relay's CONFIRMED delivery
// is recorded even though a newer claim exists (markSent is deliberately not
// fenced). The newer claim's own send is then a replay at the consumer and its
// markSent a no-op.
func TestDBRelayStaleSuccessStillMarksSent(t *testing.T) {
	pool := dbtest.Pool(t)
	s, srv := newSink(t, sink.Config{})
	id, _ := enqueue(t, pool, "rss_1")
	a, b := newTestRelay(pool, srv.URL), newTestRelay(pool, srv.URL)

	old := mustClaim(t, a)
	expireOutboxLease(t, pool, id)
	cur := mustClaim(t, b)
	if err := a.deliver(context.Background(), old); err != nil {
		t.Fatal(err)
	}
	if st := readOutbox(t, pool, id); st.Status != "sent" || st.Attempts != 2 {
		t.Fatalf("after the stale relay's 2xx: %+v, want sent (attempts 2 from the newer claim)", st)
	}
	if err := b.deliver(context.Background(), cur); err != nil {
		t.Fatal(err)
	}
	snap := s.Snapshot()
	if len(snap.Deliveries) != 2 || len(snap.Effects) != 1 || snap.Deliveries[1].Outcome != sink.OutcomeReplayed {
		t.Fatalf("sink: %d deliveries %d effects, want 2 1 with the second a replay", len(snap.Deliveries), len(snap.Effects))
	}
	if st := readOutbox(t, pool, id); st.Status != "sent" {
		t.Fatalf("row %+v, want still sent", st)
	}
}

// A claim that finds attempts above maxAttempts (every earlier attempt crashed
// before recording an outcome) dead-letters the row WITHOUT sending, records
// maxAttempts, and is fenced by its token.
func TestDBRelayClaimDeadLettersOverMax(t *testing.T) {
	pool := dbtest.Pool(t)
	s, srv := newSink(t, sink.Config{})
	r := newTestRelay(pool, srv.URL)

	id, _ := enqueue(t, pool, "rcd_1")
	setOutboxAttempts(t, pool, id, maxAttempts)
	mustProcess(t, r, true)
	st := readOutbox(t, pool, id)
	if st.Status != "dead" || st.Attempts != maxAttempts || st.Sent ||
		!strings.Contains(st.LastErr, "gave up after 8 attempts") {
		t.Fatalf("row %+v, want dead with %d attempts and the give-up reason", st, maxAttempts)
	}
	if n := len(s.Snapshot().Deliveries); n != 0 {
		t.Fatalf("sink got %d deliveries, want 0 (no send on the over-max claim)", n)
	}

	// Fence: a stalled dead-letter must not touch a row someone re-claimed.
	id2, _ := enqueue(t, pool, "rcd_2")
	setOutboxAttempts(t, pool, id2, maxAttempts)
	stale := mustClaim(t, r) // attempts 9
	expireOutboxLease(t, pool, id2)
	cur := mustClaim(t, r) // attempts 10
	if ok, err := r.deadLetterCrashed(context.Background(), stale); err != nil || ok {
		t.Fatalf("stale dead-letter: ok=%v err=%v, want a no-op", ok, err)
	}
	if st := readOutbox(t, pool, id2); st.Status != "pending" || st.Attempts != maxAttempts+2 {
		t.Fatalf("after the stale dead-letter: %+v, want pending with %d attempts", st, maxAttempts+2)
	}
	if ok, err := r.deadLetterCrashed(context.Background(), cur); err != nil || !ok {
		t.Fatalf("current dead-letter: ok=%v err=%v", ok, err)
	}
	if st := readOutbox(t, pool, id2); st.Status != "dead" || st.Attempts != maxAttempts {
		t.Fatalf("after the current dead-letter: %+v", st)
	}
}

// "Dead but delivered": every attempt reached the consumer, which recorded the
// effect and lost the ack. The relay gives up after 8 attempts, so the row is
// dead although the consumer has exactly one effect. This is why the checker
// reports outbox_dead, never "not delivered".
func TestDBRelayDeadButDelivered(t *testing.T) {
	pool := dbtest.Pool(t)
	s, srv := newSink(t, sink.Config{LostAckRate: 1, Seed: 1})
	id, _ := enqueue(t, pool, "rdd_1")
	r := newTestRelay(pool, srv.URL)
	for i := 0; i < maxAttempts; i++ {
		mustProcess(t, r, true)
		expireOutboxLease(t, pool, id)
	}
	if st := readOutbox(t, pool, id); st.Status != "dead" || st.Sent {
		t.Fatalf("row %+v, want dead", st)
	}
	snap := s.Snapshot()
	if len(snap.Deliveries) != maxAttempts || len(snap.Effects) != 1 || snap.LostAcks != maxAttempts {
		t.Fatalf("sink: %d deliveries %d effects %d lost acks, want %d 1 %d",
			len(snap.Deliveries), len(snap.Effects), snap.LostAcks, maxAttempts, maxAttempts)
	}
}

// attempts is lowered once, when deadLetterCrashed records maxAttempts on a row
// claimed at maxAttempts+1. A relay stalled on its claim at attempt 8 then
// holds a token that matches the dead row again (attempts = 8): only the
// status = 'pending' guard keeps its late failure from rewriting the dead row.
func TestDBRelayStaleFailureAfterDeadIgnored(t *testing.T) {
	pool := dbtest.Pool(t)
	id, _ := enqueue(t, pool, "rsd_1")
	stale := newTestRelay(pool, statusServer(t, http.StatusServiceUnavailable).URL)
	other := newTestRelay(pool, statusServer(t, http.StatusServiceUnavailable).URL)

	setOutboxAttempts(t, pool, id, maxAttempts-1)
	old := mustClaim(t, stale) // attempts 8, then the relay stalls
	if old.attempts != maxAttempts {
		t.Fatalf("stale claim at attempt %d, want %d", old.attempts, maxAttempts)
	}
	// It is presumed crashed: attempts 8 never recorded an outcome. Another
	// relay claims at 9 and dead-letters, which lowers attempts back to 8.
	setOutboxAttempts(t, pool, id, maxAttempts)
	mustProcess(t, other, true)
	dead := readOutbox(t, pool, id)
	if dead.Status != "dead" || dead.Attempts != maxAttempts || !strings.Contains(dead.LastErr, "gave up after 8 attempts") {
		t.Fatalf("setup: row %+v, want dead at attempts %d with the give-up reason", dead, maxAttempts)
	}

	// The stalled relay finally hears its 503; its token (id, 8) matches again.
	if err := stale.deliver(context.Background(), old); err != nil {
		t.Fatalf("stale deliver: %v", err)
	}
	if st := readOutbox(t, pool, id); !sameRow(st, dead) {
		t.Fatalf("after the stale failure: %+v, want the dead row untouched: %+v", st, dead)
	}
}

// A stale relay's confirmed 2xx marks the row sent (markSent is unfenced); the
// newer claim's later failure must then find nothing to update, even though its
// token (id, attempts) still matches.
func TestDBRelayStaleFailureAfterSentIgnored(t *testing.T) {
	pool := dbtest.Pool(t)
	_, okSrv := newSink(t, sink.Config{})
	id, _ := enqueue(t, pool, "rsn_1")
	a := newTestRelay(pool, okSrv.URL)
	b := newTestRelay(pool, statusServer(t, http.StatusServiceUnavailable).URL)

	first := mustClaim(t, a)
	expireOutboxLease(t, pool, id)
	second := mustClaim(t, b)
	if first.attempts != 1 || second.attempts != 2 {
		t.Fatalf("claims %d and %d, want 1 and 2", first.attempts, second.attempts)
	}
	if err := a.deliver(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	sentAt := func() time.Time {
		var ts time.Time
		if err := pool.QueryRow(context.Background(), `SELECT sent_at FROM outbox WHERE id = $1`, id).Scan(&ts); err != nil {
			t.Fatalf("read sent_at: %v", err)
		}
		return ts
	}
	before, ts := readOutbox(t, pool, id), sentAt()
	if before.Status != "sent" {
		t.Fatalf("setup: row %+v, want sent", before)
	}

	if err := b.deliver(context.Background(), second); err != nil {
		t.Fatalf("stale failure returned an error: %v", err)
	}
	if st := readOutbox(t, pool, id); !sameRow(st, before) || !sentAt().Equal(ts) {
		t.Fatalf("after the failure: %+v, want the sent row untouched: %+v", st, before)
	}
}

// sameRow compares two reads of a row, ignoring LeaseLeft (it is relative to
// now() and drifts between reads; NextAt is the stable form).
func sameRow(a, b outboxState) bool {
	a.LeaseLeft, b.LeaseLeft = 0, 0
	return a.NextAt.Equal(b.NextAt) && a.Status == b.Status && a.Attempts == b.Attempts &&
		a.LastErr == b.LastErr && a.Sent == b.Sent && a.Payload == b.Payload
}
