package sim

// DB tests for the outbox checker (phase 9 step 9c): one control per
// DB-side rule against real rows written by app.Apply, the sink side fed by
// the real sink, the undo snapshot around a real admin.Undo, and
// WaitOutboxIdle. Every checker entry point is called here (lesson of 8b: a
// checker no test calls can be a no-op and every test still passes).
// Skipped unless DB tests are enabled; see internal/dbtest.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/admin"
	"github.com/Deepak1365/relayguard/internal/dbtest"
	"github.com/Deepak1365/relayguard/internal/outbox"
	"github.com/Deepak1365/relayguard/internal/sink"
)

// fixtureEvents is history(tag)'s events in TRUE order (by created): the
// update at T+2 comes before the one at T+3, which is why it is stale when
// delivered last. The unhandled type is part of the history but expects no
// message.
func fixtureEvents(tag string) []Event {
	id := func(s string) string { return dbtest.EventPrefix + tag + "_" + s }
	sub := "sub_dbtest_" + tag + "_1"
	return []Event{
		{ID: id("cus"), Type: "customer.created", ObjectID: "cus_dbtest_" + tag + "_1"},
		{ID: id("inv"), Type: "invoice.paid", ObjectID: "in_dbtest_" + tag + "_1"},
		{ID: id("sub_c"), Type: "customer.subscription.created", ObjectID: sub},
		{ID: id("sub_old"), Type: "customer.subscription.updated", ObjectID: sub},
		{ID: id("sub_u"), Type: "customer.subscription.updated", ObjectID: sub},
		{ID: id("skip"), Type: "charge.refunded", ObjectID: "ch_dbtest_" + tag},
	}
}

func outboxCheck(t *testing.T, pool *pgxpool.Pool, tag string, snap *sink.Snapshot, delivery bool) (OutboxMeasures, []Violation) {
	t.Helper()
	m, v, err := checkOutbox(context.Background(), pool, testScope(tag), expectOutbox(fixtureEvents(tag)), snap, delivery)
	if err != nil {
		t.Fatalf("checkOutbox(%s): %v", tag, err)
	}
	return m, v
}

func evID(tag, suffix string) string { return dbtest.EventPrefix + tag + "_" + suffix }

func keyOf(tag, suffix, kind string) string { return outbox.IdempotencyKey(evID(tag, suffix), kind) }

// markSent marks every outbox row of tag's scope sent, as a relay would.
func markSent(t *testing.T, pool *pgxpool.Pool, tag string) {
	t.Helper()
	mustExec(t, pool, `
		UPDATE outbox o SET status = 'sent', sent_at = now()
		FROM inbox i WHERE i.id = o.inbox_id AND left(i.event_id, length($1)) = $1`, testScope(tag).events)
}

// One DB control per DB-side rule. Each subtest has its own scope (tag), so
// a damaged scope cannot leak into another's verdict.
func TestDBCheckOutboxRules(t *testing.T) {
	pool := dbtest.Pool(t)

	t.Run("clean", func(t *testing.T) {
		history(t, pool, "oc")
		m, v := outboxCheck(t, pool, "oc", nil, false)
		wantViolations(t, v)
		if m.Rows != 4 { // welcome, receipt, 2 notices (created, newest update)
			t.Fatalf("outbox rows %d, want 4", m.Rows)
		}
		// With delivery rules on, the untouched (pending) rows are not sent...
		_, v = outboxCheck(t, pool, "oc", nil, true)
		wantViolations(t, v,
			"outbox_not_sent "+evID("oc", "cus")+"/welcome_email",
			"outbox_not_sent "+evID("oc", "inv")+"/receipt_email",
			"outbox_not_sent "+evID("oc", "sub_c")+"/subscription_notice",
			"outbox_not_sent "+evID("oc", "sub_u")+"/subscription_notice")
		// ...and once a relay marked them sent, the scope is clean again.
		markSent(t, pool, "oc")
		_, v = outboxCheck(t, pool, "oc", nil, true)
		wantViolations(t, v)
	})

	t.Run("outbox_missing", func(t *testing.T) {
		history(t, pool, "om")
		mustExec(t, pool, `DELETE FROM outbox WHERE idempotency_key = $1`, keyOf("om", "cus", "welcome_email"))
		_, v := outboxCheck(t, pool, "om", nil, false)
		wantViolations(t, v, "outbox_missing "+evID("om", "cus")+"/welcome_email")
	})

	// The circular case: the system calls the subscription's true-order last
	// event stale and enqueues nothing. The inbox-based expectation agrees
	// with it; only the model cross-check catches it.
	t.Run("outbox_missing model cross-check", func(t *testing.T) {
		history(t, pool, "ox")
		mustExec(t, pool, `UPDATE inbox SET status = 'stale' WHERE event_id = $1`, evID("ox", "sub_u"))
		mustExec(t, pool, `DELETE FROM outbox WHERE idempotency_key = $1`, keyOf("ox", "sub_u", "subscription_notice"))
		_, v := outboxCheck(t, pool, "ox", nil, false)
		wantViolations(t, v, "outbox_missing "+evID("ox", "sub_u")+"/subscription_notice")
		if !strings.Contains(v[0].Detail, "model cross-check") {
			t.Errorf("detail %q, want the model cross-check named", v[0].Detail)
		}
	})

	t.Run("outbox_unexpected", func(t *testing.T) {
		f := history(t, pool, "ou")
		mustExec(t, pool, `
			INSERT INTO outbox (inbox_id, generation, kind, idempotency_key, payload)
			VALUES ($1, 0, 'subscription_notice', $2, '{}')`, f.stale, keyOf("ou", "sub_old", "subscription_notice"))
		_, v := outboxCheck(t, pool, "ou", nil, false)
		wantViolations(t, v, "outbox_unexpected "+evID("ou", "sub_old")+"/subscription_notice")
	})

	t.Run("outbox_bad_generation", func(t *testing.T) {
		history(t, pool, "og")
		mustExec(t, pool, `UPDATE outbox SET generation = 1 WHERE idempotency_key = $1`, keyOf("og", "inv", "receipt_email"))
		_, v := outboxCheck(t, pool, "og", nil, false)
		wantViolations(t, v, "outbox_bad_generation "+evID("og", "inv")+"/receipt_email")
	})

	t.Run("outbox_not_sent", func(t *testing.T) {
		history(t, pool, "on")
		markSent(t, pool, "on")
		mustExec(t, pool, `UPDATE outbox SET status = 'pending', sent_at = NULL WHERE idempotency_key = $1`,
			keyOf("on", "sub_c", "subscription_notice"))
		_, v := outboxCheck(t, pool, "on", nil, true)
		wantViolations(t, v, "outbox_not_sent "+evID("on", "sub_c")+"/subscription_notice")
	})

	t.Run("outbox_dead", func(t *testing.T) {
		history(t, pool, "od")
		markSent(t, pool, "od")
		mustExec(t, pool, `UPDATE outbox SET status = 'dead', sent_at = NULL WHERE idempotency_key = $1`,
			keyOf("od", "inv", "receipt_email"))
		_, v := outboxCheck(t, pool, "od", nil, true)
		wantViolations(t, v, "outbox_dead "+evID("od", "inv")+"/receipt_email")
	})
}

// deliver posts one stored message to the real sink, the way the relay does.
func deliver(t *testing.T, s *sink.Sink, key, payload string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(payload))
	if key != "" {
		req.Header.Set(outbox.HeaderIdempotencyKey, key)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec.Code
}

// storedMessages returns tag's outbox rows as (key, payload text), id order.
func storedMessages(t *testing.T, pool *pgxpool.Pool, tag string) [][2]string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT o.idempotency_key, o.payload::text FROM outbox o JOIN inbox i ON i.id = o.inbox_id
		WHERE left(i.event_id, length($1)) = $1 ORDER BY o.id`, testScope(tag).events)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var m [2]string
		if err := rows.Scan(&m[0], &m[1]); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// The sink side through the real entry point and the real sink: stored
// payloads posted with their keys are clean; a resend with the same key is
// absorbed (measured, not a violation); a resend under a different key (what
// a sender with a random key per attempt does) is effect_duplicate, because
// the sink attributes effects by the body's event_id/kind.
func TestDBCheckOutboxSinkSide(t *testing.T) {
	pool := dbtest.Pool(t)
	history(t, pool, "os")
	markSent(t, pool, "os")
	s := sink.New(sink.Config{})
	msgs := storedMessages(t, pool, "os")
	for _, m := range msgs {
		if code := deliver(t, s, m[0], m[1]); code != http.StatusOK {
			t.Fatalf("deliver %s: %d", m[0], code)
		}
	}
	snap := s.Snapshot()
	m, v := outboxCheck(t, pool, "os", &snap, true)
	wantViolations(t, v)
	if m.Effects != 4 || m.RawDeliveries != 4 || m.Absorbed != 0 {
		t.Fatalf("measures %+v, want 4 effects, 4 raw, 0 absorbed", m)
	}

	// Lost ack / crash after send: same key, same bytes again.
	deliver(t, s, msgs[0][0], msgs[0][1])
	snap = s.Snapshot()
	m, v = outboxCheck(t, pool, "os", &snap, true)
	wantViolations(t, v)
	if m.Effects != 4 || m.RawDeliveries != 5 || m.Absorbed != 1 {
		t.Fatalf("measures after a resend %+v, want 4 effects, 5 raw, 1 absorbed", m)
	}

	// Same message under a fresh key: a second effect for the (event, kind),
	// and the key does not parse to the body's event and kind (FP-b).
	deliver(t, s, "rg:random:1", msgs[1][1])
	snap = s.Snapshot()
	_, v = outboxCheck(t, pool, "os", &snap, true)
	wantViolations(t, v, "effect_duplicate "+evID("os", "inv")+"/receipt_email",
		"effect_key_mismatch key rg:random:1")
}

// Undo may change the outbox only by compensation: a real admin.Undo between
// two snapshots (it cancels a never-claimed notice) is clean; the negative
// controls, each against a fresh baseline, change a row's payload and delete
// a row, and the compare must see each.
func TestDBOutboxSnapshotAroundUndo(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	history(t, pool, "us")
	s := sink.New(sink.Config{})
	for _, m := range storedMessages(t, pool, "us") {
		deliver(t, s, m[0], m[1])
	}
	snap := func() OutboxSnapshot {
		t.Helper()
		ss := s.Snapshot()
		o, err := snapshotOutbox(ctx, pool, testScope("us"), &ss)
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	before := snap()
	if len(before.Rows) != 4 || len(before.Effects) != 4 {
		t.Fatalf("snapshot has %d rows, %d effects; want 4 and 4", len(before.Rows), len(before.Effects))
	}
	var subU int64
	if err := pool.QueryRow(ctx, `SELECT id FROM inbox WHERE event_id = $1`, evID("us", "sub_u")).Scan(&subU); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Undo(ctx, pool, admin.UndoRequest{InboxID: subU, Actor: "dbtest", Reason: "outbox snapshot"}, admin.Options{}); err != nil {
		t.Fatalf("undo: %v", err)
	}
	// Undo cancels sub_u's pending, never-claimed notice (UC-b): the one change
	// the narrowed comparison allows (UC-c), so this is clean again.
	after := snap()
	if got := after.Rows[len(after.Rows)-1]; got.Status != outbox.StatusCancelled {
		t.Fatalf("sub_u's notice after undo: %+v, want cancelled", got)
	}
	wantViolations(t, CompareOutboxSnapshots(before, after))

	// The controls below compare against the post-undo state, so each one
	// still proves on its own that the comparison sees the change.
	before = snap()
	wantViolations(t, CompareOutboxSnapshots(before, snap()))
	mustExec(t, pool, `UPDATE outbox SET payload = payload || '{"x":1}' WHERE idempotency_key = $1`,
		keyOf("us", "sub_u", "subscription_notice"))
	wantViolations(t, CompareOutboxSnapshots(before, snap()), "undo_outbox_changed outbox")

	// Fresh baseline after the payload edit, so the delete control below
	// fails only if the delete itself goes unnoticed.
	before = snap()
	mustExec(t, pool, `DELETE FROM outbox WHERE idempotency_key = $1`, keyOf("us", "cus", "welcome_email"))
	after = snap()
	if len(after.Rows) != 3 {
		t.Fatalf("rows after delete %d, want 3", len(after.Rows))
	}
	wantViolations(t, CompareOutboxSnapshots(before, after), "undo_outbox_changed outbox")
}

// WaitOutboxIdle must wait for pending rows (else the sink snapshot is taken
// while the relay is still sending) and give up at the timeout.
func TestDBWaitOutboxIdle(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	history(t, pool, "ow")

	pending, timedOut, err := WaitOutboxIdle(ctx, pool, 300*time.Millisecond)
	if err != nil || !timedOut || pending != 4 {
		t.Fatalf("WaitOutboxIdle with 4 pending rows = %d, %v, %v; want 4, timed out", pending, timedOut, err)
	}

	start := time.Now()
	done := make(chan error, 1)
	go func() {
		time.Sleep(600 * time.Millisecond)
		_, err := pool.Exec(ctx, `UPDATE outbox SET status = 'sent', sent_at = now()`)
		done <- err
	}()
	pending, timedOut, err = WaitOutboxIdle(ctx, pool, 10*time.Second)
	if err != nil || timedOut || pending != 0 {
		t.Fatalf("WaitOutboxIdle = %d, %v, %v; want 0, not timed out", pending, timedOut, err)
	}
	if waited := time.Since(start); waited < 500*time.Millisecond {
		t.Fatalf("returned after %s, before the rows were sent", waited)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// sendRow marks one outbox row sent after delivering its stored message to
// s, as a relay would on its first attempt.
func sendRow(t *testing.T, pool *pgxpool.Pool, s *sink.Sink, key string) {
	t.Helper()
	var payload string
	if err := pool.QueryRow(context.Background(), `SELECT payload::text FROM outbox WHERE idempotency_key = $1`, key).Scan(&payload); err != nil {
		t.Fatalf("payload of %s: %v", key, err)
	}
	if code := deliver(t, s, key, payload); code != http.StatusOK {
		t.Fatalf("deliver %s: %d", key, code)
	}
	mustExec(t, pool, `UPDATE outbox SET status = 'sent', sent_at = now(), attempts = attempts + 1 WHERE idempotency_key = $1`, key)
}

// GuardedUndo is the one place that snapshots around the undo phase, so the
// compare call inside it must be pinned: a no-op step is clean; real undos
// that cancel a never-claimed row and retract a sent one (with the
// retraction delivered) are clean; any other change to an original row, or a
// new effect that is not a retraction, must come out as undo_outbox_changed.
// Without this a deleted compare call would fail no test.
func TestDBGuardedUndo(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	history(t, pool, "gu")
	s := sink.New(sink.Config{})
	// cus and sub_c are sent and delivered; inv and sub_u stay pending,
	// never claimed.
	sendRow(t, pool, s, keyOf("gu", "cus", "welcome_email"))
	sendRow(t, pool, s, keyOf("gu", "sub_c", "subscription_notice"))
	effects := func() *sink.Snapshot { ss := s.Snapshot(); return &ss }
	sc := testScope("gu")

	v, _, err := guardedUndo(ctx, pool, sc, effects, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	wantViolations(t, v)

	// The allowed changes: sub_u's notice cancelled, sub_c's retracted, and
	// the retraction delivered and marked sent inside the phase. The returned
	// sink snapshot must be the one the "after" comparison used (the second
	// effects call), not the first one and not a later one: cmd/chaos hands it
	// to CheckCompensation (S2).
	var taken []*sink.Snapshot
	recording := func() *sink.Snapshot { p := effects(); taken = append(taken, p); return p }
	v, afterSink, err := guardedUndo(ctx, pool, sc, recording, func() error {
		mustUndo(t, pool, inboxIDOf(t, pool, "gu_sub_u"))
		mustUndo(t, pool, inboxIDOf(t, pool, "gu_sub_c"))
		sendRow(t, pool, s, keyOf("gu", "sub_c", outbox.KindUndoNotice))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantViolations(t, v)
	if len(taken) != 2 || afterSink != taken[1] {
		t.Fatalf("guardedUndo returned sink snapshot %p, want the after snapshot (calls %v)", afterSink, taken)
	}
	if n := len(afterSink.Effects); n != 3 || afterSink.Effects[2].Kind != outbox.KindUndoNotice {
		t.Fatalf("after snapshot has %d effects, want 3 ending in the retraction delivered inside the step", n)
	}
	if _, none, err := guardedUndo(ctx, pool, sc, nil, func() error { return nil }); err != nil || none != nil {
		t.Fatalf("without a sink: snapshot %v, err %v; want nil, nil", none, err)
	}

	// Status-only changes to an original of an event that is still done:
	// a cancel, and pending -> dead. Neither is the allowed cancel.
	for _, st := range []string{outbox.StatusCancelled, "dead"} {
		v, _, err = guardedUndo(ctx, pool, sc, nil, func() error {
			mustExec(t, pool, `UPDATE outbox SET status = $2 WHERE idempotency_key = $1`, keyOf("gu", "inv", "receipt_email"), st)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		wantViolations(t, v, "undo_outbox_changed outbox")
		mustExec(t, pool, `UPDATE outbox SET status = 'pending' WHERE idempotency_key = $1`, keyOf("gu", "inv", "receipt_email"))
	}

	v, _, err = guardedUndo(ctx, pool, sc, nil, func() error {
		mustExec(t, pool, `UPDATE outbox SET payload = payload || '{"x":1}' WHERE idempotency_key = $1`,
			keyOf("gu", "sub_u", "subscription_notice"))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantViolations(t, v, "undo_outbox_changed outbox")

	v, _, err = guardedUndo(ctx, pool, sc, effects, func() error {
		deliver(t, s, "rg:other:1", `{"to":"x","event_id":"e","kind":"welcome_email"}`)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantViolations(t, v, "undo_outbox_changed sink")

	// A failing step is returned, not judged.
	if _, _, err := guardedUndo(ctx, pool, sc, nil, func() error { return context.Canceled }); err == nil {
		t.Fatal("step error was swallowed")
	}
}

// CheckCompensation against what the real admin.Undo writes: one sent
// original (sub_c), one dead original that still reached the sink (inv: lost
// ack on the last attempt) and one pending, never-claimed original (sub_u).
// After undo and delivery of the two retractions the scope is clean, with
// compensations=2 cancellations=1 retractions_unmatched=0. Controls on the
// same database state: a sink that never saw the dead original (counted, not
// judged), and a sink that never got a retraction (effect_missing).
func TestDBCheckCompensationRealUndo(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	history(t, pool, "cc")
	s := sink.New(sink.Config{})
	sendRow(t, pool, s, keyOf("cc", "cus", "welcome_email")) // stays done
	sendRow(t, pool, s, keyOf("cc", "sub_c", "subscription_notice"))
	invKey := keyOf("cc", "inv", "receipt_email")
	sendRow(t, pool, s, invKey)
	mustExec(t, pool, `UPDATE outbox SET status = 'dead', sent_at = NULL, attempts = 8, last_error = 'lost ack' WHERE idempotency_key = $1`, invKey)

	for _, ev := range []string{"sub_u", "sub_c", "inv"} {
		mustUndo(t, pool, inboxIDOf(t, pool, "cc_"+ev))
	}
	// Without a relay or sink: only the DB rules, and the retractions are
	// still pending (delivery not judged).
	m, v, err := checkCompensation(ctx, pool, testScope("cc"), expectOutbox(fixtureEvents("cc")), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	wantViolations(t, v)
	if want := (CompensationMeasures{Compensations: 2, Cancellations: 1}); m != want {
		t.Fatalf("measures before delivery %+v, want %+v", m, want)
	}

	// The sink as it was before the retractions went out, for the controls.
	beforeRetractions := s.Snapshot()
	sendRow(t, pool, s, keyOf("cc", "sub_c", outbox.KindUndoNotice))
	sendRow(t, pool, s, keyOf("cc", "inv", outbox.KindUndoNotice))
	run := func(snap sink.Snapshot) (CompensationMeasures, []Violation) {
		t.Helper()
		m, v, err := checkCompensation(ctx, pool, testScope("cc"), expectOutbox(fixtureEvents("cc")), &snap, true)
		if err != nil {
			t.Fatal(err)
		}
		return m, v
	}
	full := s.Snapshot()
	m, v = run(full)
	wantViolations(t, v)
	if want := (CompensationMeasures{Compensations: 2, Cancellations: 1}); m != want {
		t.Fatalf("measures %+v, want %+v", m, want)
	}

	// Control: the dead receipt never reached the sink.
	noOrig := full
	noOrig.Effects = nil
	for _, e := range full.Effects {
		if e.Key != invKey {
			noOrig.Effects = append(noOrig.Effects, e)
		}
	}
	m, v = run(noOrig)
	wantViolations(t, v)
	if m.RetractionsUnmatched != 1 {
		t.Fatalf("retractions_unmatched %d, want 1", m.RetractionsUnmatched)
	}

	// Control: the sink never got sub_c's retraction (its row says sent).
	missing := beforeRetractions
	for _, e := range full.Effects {
		if e.Key == keyOf("cc", "inv", outbox.KindUndoNotice) {
			missing.Effects = append(missing.Effects, e)
		}
	}
	_, v = run(missing)
	wantViolations(t, v, "effect_missing "+evID("cc", "sub_c")+"/undo_notice")
}

// The realistic path for the generation rule: an invoice that was dead (no
// rows) is replayed with the real admin.Replay and applied again, so its
// outbox row carries generation 1 and its apply change_log rows too. The
// history must check clean; the control forces the row back to generation 0.
func TestDBOutboxCheckReplayedEvent(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	history(t, pool, "rp")

	early := dbtest.InsertEvent(t, pool, "rp_inv_early", "invoice.paid", dbtest.InvoiceObject("in_dbtest_rp_early", "cus_dbtest_rp_2", 3000))
	mustExec(t, pool, `UPDATE inbox SET status = 'dead', attempts = 8, last_error = 'unknown customer cus_dbtest_rp_2', processed_at = now() WHERE id = $1`, early)
	cus2 := dbtest.InsertEvent(t, pool, "rp_cus2", "customer.created", dbtest.CustomerObject("cus_dbtest_rp_2"))
	if got := dbtest.ApplyInbox(t, pool, cus2); got != "done" {
		t.Fatalf("second customer: %s", got)
	}
	res, err := admin.Replay(ctx, pool, admin.ReplayRequest{InboxID: early, Actor: "dbtest", Reason: "outbox checker test"}, admin.Options{})
	if err != nil || res.Outcome != admin.ReplayDone {
		t.Fatalf("replay: %+v, %v", res, err)
	}
	if got := dbtest.ApplyInbox(t, pool, early); got != "done" {
		t.Fatalf("replayed invoice: %s, want done", got)
	}

	events := append(fixtureEvents("rp"),
		Event{ID: evID("rp", "cus2"), Type: "customer.created", ObjectID: "cus_dbtest_rp_2"},
		Event{ID: evID("rp", "inv_early"), Type: "invoice.paid", ObjectID: "in_dbtest_rp_early"})
	run := func() []Violation {
		t.Helper()
		_, v, err := checkOutbox(ctx, pool, testScope("rp"), expectOutbox(events), nil, false)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	wantViolations(t, run())

	key := keyOf("rp", "inv_early", "receipt_email")
	var gen int32
	if err := pool.QueryRow(ctx, `SELECT generation FROM outbox WHERE idempotency_key = $1`, key).Scan(&gen); err != nil {
		t.Fatal(err)
	}
	if gen != 1 {
		t.Fatalf("replayed invoice's outbox generation %d, want 1", gen)
	}

	mustExec(t, pool, `UPDATE outbox SET generation = 0 WHERE idempotency_key = $1`, key)
	wantViolations(t, run(), "outbox_bad_generation "+evID("rp", "inv_early")+"/receipt_email")
}
