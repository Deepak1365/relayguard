package admin

// DB tests for what Undo does with the event's outbox messages
// (docs/undo-compensation-plan.md D1, step UC-b): cancel a never-claimed
// message, retract a sent or dead one, refuse while one is in flight. They
// replace TestDBUndoLeavesOutboxUntouched, whose rule ("undo never touches
// the outbox") this step deliberately changes. Skipped unless DB tests are
// enabled; see internal/dbtest.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/dbtest"
	"github.com/Deepak1365/relayguard/internal/outbox"
)

// originalOutbox returns the id and to_jsonb text of the inbox row's one
// original (non undo_notice) outbox message.
func originalOutbox(t *testing.T, pool *pgxpool.Pool, inboxID int64) (int64, string) {
	t.Helper()
	var id int64
	var js string
	if err := pool.QueryRow(context.Background(), `
		SELECT id, to_jsonb(o)::text FROM outbox o WHERE inbox_id = $1 AND kind <> 'undo_notice'`, inboxID).
		Scan(&id, &js); err != nil {
		t.Fatalf("original outbox row of inbox %d: %v", inboxID, err)
	}
	return id, js
}

func outboxRowJSON(t *testing.T, pool *pgxpool.Pool, id int64) string {
	t.Helper()
	var js string
	if err := pool.QueryRow(context.Background(), `SELECT to_jsonb(o)::text FROM outbox o WHERE id = $1`, id).Scan(&js); err != nil {
		t.Fatalf("outbox row %d: %v", id, err)
	}
	return js
}

func countUndoNotices(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM outbox WHERE kind = 'undo_notice'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// auditOutbox decodes detail.outbox of an audit row.
func auditOutbox(t *testing.T, a AdminAction) []OutboxAction {
	t.Helper()
	var d struct {
		Outbox *[]OutboxAction `json:"outbox"`
	}
	if err := json.Unmarshal([]byte(a.Detail), &d); err != nil {
		t.Fatalf("audit detail %s: %v", a.Detail, err)
	}
	if d.Outbox == nil {
		t.Fatalf("audit detail %s has no outbox array", a.Detail)
	}
	return *d.Outbox
}

// wantOutboxActions checks the result and the done audit row list exactly
// the expected actions.
func wantOutboxActions(t *testing.T, pool *pgxpool.Pool, id int64, res UndoResult, want []OutboxAction) {
	t.Helper()
	if !reflect.DeepEqual(res.Outbox, want) {
		t.Fatalf("result outbox %+v, want %+v", res.Outbox, want)
	}
	acts := actions(t, pool, id)
	if len(acts) != 1 || acts[0].ID != res.ActionID {
		t.Fatalf("audit rows %+v, want the one done undo", acts)
	}
	if got := auditOutbox(t, acts[0]); !reflect.DeepEqual(got, want) {
		t.Fatalf("audit detail outbox %+v, want %+v", got, want)
	}
}

// setOutbox moves an original message into a relay state.
func setOutbox(t *testing.T, pool *pgxpool.Pool, id int64, status string, attempts int) {
	t.Helper()
	switch status {
	case "sent":
		exec(t, pool, `UPDATE outbox SET status = 'sent', attempts = $2, sent_at = now() WHERE id = $1`, id, attempts)
	case "dead":
		exec(t, pool, `UPDATE outbox SET status = 'dead', attempts = $2, last_error = 'dbtest: gave up' WHERE id = $1`, id, attempts)
	case "pending":
		exec(t, pool, `UPDATE outbox SET attempts = $2 WHERE id = $1`, id, attempts)
	default:
		t.Fatalf("setOutbox: status %s", status)
	}
}

// Never claimed (pending, attempts 0): nothing was sent, so the undo cancels
// the message and enqueues no retraction.
func TestDBUndoCancelsUnclaimedOutbox(t *testing.T) {
	pool := dbtest.Pool(t)
	id := appliedCustomer(t, pool)
	origID, _ := originalOutbox(t, pool, id)

	res := mustUndo(t, pool, id)
	wantUndone(t, pool, id, res)
	rows := dbtest.Outbox(t, pool)
	if len(rows) != 1 || rows[0].Kind != outbox.KindWelcomeEmail || rows[0].Status != outbox.StatusCancelled ||
		rows[0].Attempts != 0 || rows[0].RetractsID != nil {
		t.Fatalf("outbox after undo %+v, want only the welcome email, cancelled, attempts 0", rows)
	}
	wantOutboxActions(t, pool, id, res, []OutboxAction{
		{OutboxID: origID, Kind: outbox.KindWelcomeEmail, FromStatus: "pending", Action: OutboxCancelled},
	})
}

// testRetracts: a sent or dead original stays byte-identical, and one pending
// undo_notice retracts it, with the exact key, payload, generation and link.
func testRetracts(t *testing.T, status string, attempts int) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	appliedCustomer(t, pool)
	inv := appliedInvoice(t, pool, "ur_"+status, 2000)
	origID, _ := originalOutbox(t, pool, inv)
	setOutbox(t, pool, origID, status, attempts)
	origBefore := outboxRowJSON(t, pool, origID)
	var origKey, origTo string
	var origGen int
	if err := pool.QueryRow(ctx, `SELECT idempotency_key, generation, (payload->'to')::text FROM outbox WHERE id = $1`, origID).
		Scan(&origKey, &origGen, &origTo); err != nil {
		t.Fatal(err)
	}

	res := mustUndo(t, pool, inv)
	wantUndone(t, pool, inv, res)
	if got := outboxRowJSON(t, pool, origID); got != origBefore {
		t.Fatalf("original changed by the undo:\nbefore %s\nafter  %s", origBefore, got)
	}

	var n, noticeID, retractsID int64
	var key, st string
	var gen, att int
	var inboxID int64
	var payloadOK bool
	if err := pool.QueryRow(ctx, `
		SELECT count(*) OVER (), id, inbox_id, generation, idempotency_key, status, attempts, retracts_id,
		       payload = jsonb_build_object('to', $1::text::jsonb, 'retracts_key', $2::text,
		                                    'retracts_kind', 'receipt_email', 'event_id', $3::text, 'kind', 'undo_notice')
		FROM outbox WHERE kind = 'undo_notice'`, origTo, origKey, res.EventID).
		Scan(&n, &noticeID, &inboxID, &gen, &key, &st, &att, &retractsID, &payloadOK); err != nil {
		t.Fatalf("read undo_notice: %v", err)
	}
	if n != 1 || inboxID != inv || gen != origGen || gen != res.Generation ||
		key != outbox.IdempotencyKey(res.EventID, outbox.KindUndoNotice) || st != "pending" || att != 0 ||
		retractsID != origID || !payloadOK {
		t.Fatalf("undo_notice: n=%d id=%d inbox=%d gen=%d key=%s status=%s attempts=%d retracts=%d payload ok=%v; "+
			"want one pending retraction of #%d for inbox %d", n, noticeID, inboxID, gen, key, st, att, retractsID, payloadOK, origID, inv)
	}
	wantOutboxActions(t, pool, inv, res, []OutboxAction{
		{OutboxID: origID, Kind: outbox.KindReceiptEmail, FromStatus: status, Action: OutboxCompensated, UndoNoticeID: noticeID},
	})
}

func TestDBUndoRetractsSent(t *testing.T) { testRetracts(t, "sent", 1) }

// Dead is retracted too (Q4): the last attempt may have been delivered with a
// lost acknowledgement.
func TestDBUndoRetractsDead(t *testing.T) { testRetracts(t, "dead", 8) }

// Claimed but not finished (pending, attempts > 0): the relay may be sending
// right now, so the undo is refused and audited, and changes nothing else.
func TestDBUndoRefusesInFlightOutbox(t *testing.T) {
	pool := dbtest.Pool(t)
	appliedCustomer(t, pool)
	inv := appliedInvoice(t, pool, "ur_inflight", 2000)
	origID, _ := originalOutbox(t, pool, inv)
	setOutbox(t, pool, origID, "pending", 1)
	apps, outboxBefore, inboxBefore := tablesSnapshot(t, pool), tableJSON(t, pool, "outbox"), tableJSON(t, pool, "inbox")
	clBefore := tableJSON(t, pool, "change_log")

	res, err := Undo(context.Background(), pool, undoReq(inv), Options{})
	if !errors.Is(err, ErrNotUndoable) || res.Outcome != UndoRefused || res.ActionID == 0 ||
		!strings.Contains(res.Reason, fmt.Sprintf("outbox message #%d (receipt_email) %s (attempt 1)", origID, OutboxInFlightPhrase)) {
		t.Fatalf("undo with a message in flight: %+v, %v; want ErrNotUndoable naming outbox #%d", res, err, origID)
	}
	if res.Outbox != nil {
		t.Fatalf("refused undo reports outbox actions %+v", res.Outbox)
	}
	for tb, s := range tablesSnapshot(t, pool) {
		if s != apps[tb] {
			t.Fatalf("refused undo changed %s", tb)
		}
	}
	if tableJSON(t, pool, "outbox") != outboxBefore || tableJSON(t, pool, "inbox") != inboxBefore ||
		tableJSON(t, pool, "change_log") != clBefore {
		t.Fatal("refused undo changed the outbox, inbox or change_log")
	}
	acts := actions(t, pool, inv)
	if len(acts) != 1 || acts[0].ID != res.ActionID || acts[0].Outcome != UndoRefused ||
		!strings.Contains(acts[0].Detail, fmt.Sprintf("outbox message #%d", origID)) {
		t.Fatalf("audit rows %+v, want exactly one refused undo naming outbox #%d", acts, origID)
	}
}

// A conflict refusal is decided before the outbox is touched: the outbox stays
// byte-identical even though the original was sent (a retraction would be due
// if the undo went ahead).
func TestDBUndoConflictWritesNoOutbox(t *testing.T) {
	pool := dbtest.Pool(t)
	appliedCustomer(t, pool)
	inv1 := appliedInvoice(t, pool, "ur_cf1", 2000)
	appliedInvoice(t, pool, "ur_cf2", 3000) // changes the customer row later
	origID, _ := originalOutbox(t, pool, inv1)
	setOutbox(t, pool, origID, "sent", 1)
	before := tableJSON(t, pool, "outbox")

	if cs := wantConflict(t, pool, inv1); len(cs) == 0 {
		t.Fatal("no conflicts")
	}
	if after := tableJSON(t, pool, "outbox"); after != before {
		t.Fatalf("conflict refusal changed the outbox:\nbefore %s\nafter  %s", before, after)
	}
}

// The outbox actions commit or roll back with the undo: a failure at the very
// end (marking the inbox row undone) leaves no cancel, no retraction, and no
// reported outcome or outbox actions.
func TestDBUndoOutboxRollsBackWithUndo(t *testing.T) {
	for _, status := range []string{"pending", "sent"} {
		t.Run(status, func(t *testing.T) {
			pool := dbtest.Pool(t)
			ctx := context.Background()
			dropTrigger := func() {
				pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS dbtest_fail_undone ON inbox`)
				pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS dbtest_fail_undone()`)
			}
			dropTrigger()
			t.Cleanup(dropTrigger)
			exec(t, pool, `CREATE FUNCTION dbtest_fail_undone() RETURNS trigger LANGUAGE plpgsql AS
				$$ BEGIN RAISE EXCEPTION 'dbtest: mark undone refused'; END $$`)
			// Scoped to this test's event so nothing else can trip it.
			exec(t, pool, `CREATE TRIGGER dbtest_fail_undone BEFORE UPDATE ON inbox
				FOR EACH ROW WHEN (NEW.status = 'undone' AND NEW.event_id = 'evt_dbtest_ur_rb')
				EXECUTE FUNCTION dbtest_fail_undone()`)
			appliedCustomer(t, pool)
			inv := appliedInvoice(t, pool, "ur_rb", 2000)
			origID, _ := originalOutbox(t, pool, inv)
			if status == "sent" {
				setOutbox(t, pool, origID, "sent", 1)
			}
			before := snapshot(t, pool) + tableJSON(t, pool, "outbox")

			res, err := Undo(ctx, pool, undoReq(inv), Options{})
			if err == nil || errors.Is(err, ErrNotUndoable) || errors.Is(err, ErrConflict) ||
				!strings.Contains(err.Error(), "mark undone") {
				t.Fatalf("err = %v, want the mark-undone failure", err)
			}
			if res.Outcome != "" || res.ActionID != 0 || res.Outbox != nil {
				t.Fatalf("result %+v: nothing may be reported when the undo rolled back", res)
			}
			if after := snapshot(t, pool) + tableJSON(t, pool, "outbox"); after != before {
				t.Fatalf("a rolled-back undo left changes.\nbefore:\n%s\nafter:\n%s", before, after)
			}
			if n := countUndoNotices(t, pool); n != 0 {
				t.Fatalf("%d undo_notice rows, want 0", n)
			}
		})
	}
}

// relayClaimSQL is the relay's claim statement (cmd/relay/main.go claim),
// copied so the test runs the same lock pattern against the undo. Keep it in
// step with claim in cmd/relay/main.go when that statement changes.
const relayClaimSQL = `
	WITH next AS (
		SELECT id FROM outbox
		WHERE status = 'pending' AND next_attempt_at <= now()
		ORDER BY next_attempt_at, id
		LIMIT 1
		FOR NO KEY UPDATE SKIP LOCKED
	)
	UPDATE outbox AS o
	SET attempts = o.attempts + 1,
	    next_attempt_at = now() + make_interval(secs => $1)
	FROM next
	WHERE o.id = next.id
	RETURNING o.id, o.attempts`

// The cancel-vs-claim race: a relay's claim of the message is uncommitted
// when the undo reads it. The undo must WAIT for the claim (its FOR NO KEY
// UPDATE), then see the committed attempts = 1 and refuse as in flight. A
// plain read would see attempts = 0 and decide to cancel a message that is
// being sent. The wait is observed in pg_stat_activity, not assumed from a
// sleep. Run with -count=20.
func TestDBUndoWaitsForRelayClaim(t *testing.T) {
	pool := dbtest.Pool(t)
	ctx := context.Background()
	cus := appliedCustomer(t, pool)
	inv := appliedInvoice(t, pool, "ur_claim", 2000)
	welcomeID, _ := originalOutbox(t, pool, cus)
	setOutbox(t, pool, welcomeID, "sent", 1) // so the claim picks the receipt
	origID, _ := originalOutbox(t, pool, inv)

	relay, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Rollback(ctx) // before the cleanup Truncate
	var relayPID int
	if err := relay.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&relayPID); err != nil {
		t.Fatal(err)
	}
	var claimedID int64
	var attempts int
	if err := relay.QueryRow(ctx, relayClaimSQL, 10.0).Scan(&claimedID, &attempts); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimedID != origID || attempts != 1 {
		t.Fatalf("claimed #%d attempt %d, want #%d attempt 1", claimedID, attempts, origID)
	}

	type outcome struct {
		res UndoResult
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := Undo(ctx, pool, undoReq(inv), Options{LockTimeout: 10 * time.Second, StatementTimeout: 20 * time.Second})
		done <- outcome{res, err}
	}()
	waited := false
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		var n int
		if err := pool.QueryRow(ctx, `
			SELECT count(*) FROM pg_stat_activity
			WHERE pid <> $1 AND wait_event_type = 'Lock'
			  AND query LIKE '%FROM outbox%kind <> ''undo_notice''%FOR NO KEY UPDATE%'`, relayPID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			waited = true
			break
		}
		select {
		case o := <-done:
			t.Fatalf("undo finished without waiting for the claim: %+v, %v", o.res, o.err)
		default:
		}
	}
	if err := relay.Commit(ctx); err != nil {
		t.Fatalf("commit claim: %v", err)
	}
	o := <-done
	if !waited {
		t.Error("the undo never waited on the outbox row lock held by the claim")
	}
	if !errors.Is(o.err, ErrNotUndoable) || o.res.Outcome != UndoRefused ||
		!strings.Contains(o.res.Reason, fmt.Sprintf("outbox message #%d (receipt_email) %s (attempt 1)", origID, OutboxInFlightPhrase)) {
		t.Fatalf("undo after the claim committed: %+v, %v; want ErrNotUndoable in flight", o.res, o.err)
	}
	rows := dbtest.Outbox(t, pool)
	for _, r := range rows {
		if r.Kind == outbox.KindUndoNotice || r.Status == outbox.StatusCancelled {
			t.Fatalf("outbox %+v: a refused undo cancelled or retracted something", rows)
		}
	}
	if s := readInbox(t, pool, inv); s.Status != "done" {
		t.Fatalf("inbox status %s, want done", s.Status)
	}
}

// Undo is once per event: a second undo is refused (already undone) and adds
// no second retraction.
func TestDBUndoTwiceNoSecondRetraction(t *testing.T) {
	pool := dbtest.Pool(t)
	appliedCustomer(t, pool)
	inv := appliedInvoice(t, pool, "ur_twice", 2000)
	origID, _ := originalOutbox(t, pool, inv)
	setOutbox(t, pool, origID, "sent", 1)
	mustUndo(t, pool, inv)
	before := tableJSON(t, pool, "outbox")

	res, err := Undo(context.Background(), pool, undoReq(inv), Options{})
	if !errors.Is(err, ErrNotUndoable) || res.Outcome != UndoRefused || !strings.Contains(res.Reason, "already undone") {
		t.Fatalf("second undo: %+v, %v; want ErrNotUndoable (already undone)", res, err)
	}
	if n := countUndoNotices(t, pool); n != 1 {
		t.Fatalf("%d undo_notice rows, want exactly 1", n)
	}
	if after := tableJSON(t, pool, "outbox"); after != before {
		t.Fatalf("second undo changed the outbox:\nbefore %s\nafter  %s", before, after)
	}
}
