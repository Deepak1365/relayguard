package sim

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/outbox"
	"github.com/Deepak1365/relayguard/internal/sink"
)

// Violation kinds reported by CheckOutbox (phase 9 step 9c). One kind per
// rule, so a control for one rule cannot be masked by another rule that
// reports the same kind.
//
// DB side (relayguard runs, also without -outbox):
const (
	// KindOutboxMissing: no outbox row for an expected message (see
	// outboxExpectation for where each expectation comes from).
	KindOutboxMissing = "outbox_missing"
	// KindOutboxUnexpected: a row for an event that is not in the history
	// (poison included), whose kind does not belong to the event's type, or
	// whose event is not done/undone (stale, skipped, dead, pending).
	KindOutboxUnexpected = "outbox_unexpected"
	// KindOutboxBadGeneration: the row's generation is not the generation of
	// its inbox row's apply change_log rows.
	KindOutboxBadGeneration = "outbox_bad_generation"
	// KindOutboxNotSent (-outbox only): still pending after WaitOutboxIdle.
	KindOutboxNotSent = "outbox_not_sent"
	// KindOutboxDead (-outbox only): the relay gave up on the row. Not "not
	// delivered": the sink may have the effect anyway (lost acks).
	KindOutboxDead = "outbox_dead"
)

// Sink side (-outbox only):
const (
	// KindEffectMissing: an expected message has no effect at the sink, or a
	// row the relay marked sent has no effect under its key.
	KindEffectMissing = "effect_missing"
	// KindEffectDuplicate: more than one distinct effect for one (event,
	// kind). The headline "0 duplicates" is about this kind only; raw
	// duplicate deliveries are expected and measured, not judged.
	KindEffectDuplicate = "effect_duplicate"
	// KindEffectUnexpected: an effect for an event that is not in the history,
	// is not done/undone, has the wrong kind, or cannot be attributed.
	KindEffectUnexpected = "effect_unexpected"
	// KindEffectConflict: the sink saw the same key with a different body.
	KindEffectConflict = "effect_conflict"
	// KindEffectKeyMismatch: an effect arrived under a key that does not parse
	// to the (event, kind) its body names. Its own kind, not effect_conflict
	// (same key, different body), so the two rules cannot mask each other.
	KindEffectKeyMismatch = "effect_key_mismatch"
)

// KindUndoOutboxChanged: the undo phase (-undo-all) changed outbox rows or
// sink effects. Undo must never touch them: an email cannot be unsent, and
// Phase 9 has no compensation (Q3).
const KindUndoOutboxChanged = "undo_outbox_changed"

// outboxFact is one message identity: what a consumer would see once.
type outboxFact struct {
	EventID string
	Kind    string
}

func (f outboxFact) subject() string { return f.EventID + "/" + f.Kind }

// messageKind is the outbox kind an event type produces, "" for none.
// Deliberately a copy of the business rule, not a call into internal/app:
// the checker is the independent judge (like expectedApplyTables).
func messageKind(eventType string) string {
	switch eventType {
	case "customer.created":
		return "welcome_email"
	case "invoice.paid":
		return "receipt_email"
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted":
		return "subscription_notice"
	}
	return ""
}

// outboxExpectation is what the generated history says about messages,
// computed without the database.
//
// Welcome and receipt messages come from the model: one per customer.created
// and one per invoice.paid event, whatever the system did. That is the strong
// check.
//
// Subscription notices are WEAKER: whether an update writes depends on
// delivery order (a stale one writes nothing and must send nothing), and the
// harness does not replay the order the worker saw. So the expected notices
// are taken from the system's own inbox status (done/undone), which is
// circular: a worker that wrongly marked an event stale would also not be
// expected to send its notice. The model cross-check limits that: the
// true-order last event of each subscription can never be stale (nothing is
// newer), so its notice is expected from the model alone. The plan's second
// mitigation, "notices <= subscription events", holds by construction here:
// a notice row or effect must belong to a distinct history event of that
// subscription (outbox_unexpected / effect_unexpected otherwise, outbox_once
// in the schema, effect_duplicate at the sink), so it needs no rule of its own.
type outboxExpectation struct {
	types   map[string]string     // event id -> type, for every history event
	order   []string              // history event ids in true order
	model   map[outboxFact]bool   // welcome/receipt messages from the model
	lastSub map[outboxFact]string // notice of each subscription's last event -> subscription id
}

// expectOutbox derives the expectation from the history (true order, the
// same order Model uses). Poison events are not part of the history.
func expectOutbox(events []Event) outboxExpectation {
	exp := outboxExpectation{types: map[string]string{}, model: map[outboxFact]bool{}, lastSub: map[outboxFact]string{}}
	last := map[string]string{} // subscription id -> last event id
	var subs []string
	for _, e := range events {
		exp.types[e.ID] = e.Type
		exp.order = append(exp.order, e.ID)
		switch k := messageKind(e.Type); k {
		case "welcome_email", "receipt_email":
			exp.model[outboxFact{e.ID, k}] = true
		case "subscription_notice":
			if _, seen := last[e.ObjectID]; !seen {
				subs = append(subs, e.ObjectID)
			}
			last[e.ObjectID] = e.ID
		}
	}
	for _, sub := range subs {
		exp.lastSub[outboxFact{last[sub], "subscription_notice"}] = sub
	}
	return exp
}

// outboxRow is one outbox row in scope, as the checker reads it.
type outboxRow struct {
	ID         int64
	EventID    string
	Kind       string
	Generation int32
	Status     string
	Key        string
}

// outboxFacts is the database side, read in one snapshot.
type outboxFacts struct {
	status   map[string]string  // event id -> inbox status, for every in-scope inbox row
	applyGen map[string][]int32 // event id -> distinct generations of its apply change_log rows
	rows     []outboxRow        // in id order
}

// expected is the full set of messages that must exist: the model's
// welcome/receipt messages, a notice for every subscription event that the
// inbox says was applied, and the model cross-check notices. The value says
// where the expectation came from, for the violation detail.
func (exp outboxExpectation) expected(facts outboxFacts) map[outboxFact]string {
	want := map[outboxFact]string{}
	for f := range exp.model {
		want[f] = "from the model"
	}
	for _, id := range exp.order {
		if messageKind(exp.types[id]) != "subscription_notice" {
			continue
		}
		if st := facts.status[id]; st == "done" || st == "undone" {
			want[outboxFact{id, "subscription_notice"}] = "inbox status " + st + " (weaker: the system's own verdict)"
		}
	}
	for f, sub := range exp.lastSub {
		if _, ok := want[f]; !ok {
			want[f] = fmt.Sprintf("model cross-check: last event of %s in true order (weaker check for notices)", sub)
		}
	}
	return want
}

// unexpectedReason says why a message for f must not exist, "" if it may.
// Shared by the row rule and the effect rule so the two sides cannot judge
// the same message differently.
func (exp outboxExpectation) unexpectedReason(f outboxFact, facts outboxFacts) string {
	typ, ok := exp.types[f.EventID]
	switch {
	case f.EventID == "" || f.Kind == "":
		return "cannot be attributed to an event and kind"
	case !ok:
		return "event is not in the generated history"
	case messageKind(typ) != f.Kind:
		return fmt.Sprintf("kind %s, but a %s event produces %q", f.Kind, typ, messageKind(typ))
	}
	switch st, seen := facts.status[f.EventID]; {
	case !seen:
		return "event is not in the inbox"
	case st != "done" && st != "undone":
		return "event is " + st
	}
	return ""
}

// orderedFacts returns the keys of want in history order, kinds sorted, so
// violations come out in a stable order.
func (exp outboxExpectation) orderedFacts(want map[outboxFact]string) []outboxFact {
	pos := map[string]int{}
	for i, id := range exp.order {
		pos[id] = i
	}
	fs := make([]outboxFact, 0, len(want))
	for f := range want {
		fs = append(fs, f)
	}
	sort.Slice(fs, func(i, j int) bool {
		if pos[fs[i].EventID] != pos[fs[j].EventID] {
			return pos[fs[i].EventID] < pos[fs[j].EventID]
		}
		return fs[i].Kind < fs[j].Kind
	})
	return fs
}

// judgeOutboxRows applies the DB-side rules. Per row, the first failing rule
// is reported (unexpected, generation, then delivery state), one violation
// per row; then every expected message without a row is outbox_missing.
// delivery enables outbox_not_sent and outbox_dead (only meaningful when a
// relay ran: without -outbox every row stays pending by design).
func judgeOutboxRows(exp outboxExpectation, facts outboxFacts, delivery bool) []Violation {
	var v []Violation
	have := map[outboxFact]bool{}
	for _, r := range facts.rows {
		f := outboxFact{r.EventID, r.Kind}
		have[f] = true
		subj := f.subject()
		if why := exp.unexpectedReason(f, facts); why != "" {
			v = append(v, Violation{KindOutboxUnexpected, subj, fmt.Sprintf("outbox row #%d: %s", r.ID, why)})
			continue
		}
		if gens := facts.applyGen[r.EventID]; len(gens) != 1 || gens[0] != r.Generation {
			v = append(v, Violation{KindOutboxBadGeneration, subj,
				fmt.Sprintf("outbox row #%d: generation %d, apply change_log generation(s) %v", r.ID, r.Generation, gens)})
			continue
		}
		if !delivery {
			continue
		}
		switch r.Status {
		case "pending":
			v = append(v, Violation{KindOutboxNotSent, subj, fmt.Sprintf("outbox row #%d still pending after the wait", r.ID)})
		case "dead":
			v = append(v, Violation{KindOutboxDead, subj,
				fmt.Sprintf("outbox row #%d dead-lettered by the relay (the sink may still have the effect)", r.ID)})
		}
	}
	want := exp.expected(facts)
	for _, f := range exp.orderedFacts(want) {
		if !have[f] {
			v = append(v, Violation{KindOutboxMissing, f.subject(), "no outbox row; expected " + want[f]})
		}
	}
	return v
}

// OutboxMeasures are the measured, not judged, numbers of one seed.
type OutboxMeasures struct {
	Rows             int // outbox rows in scope
	RawDeliveries    int // requests the sink recorded (503-injected ones are not recorded)
	Effects          int // distinct effects
	Absorbed         int // sum over keys of (recorded deliveries - 1): duplicates the key absorbed
	InjectedFailures int // 503s the sink answered before recording
	LostAcks         int // 500s the sink answered after recording
}

func measure(facts outboxFacts, snap *sink.Snapshot) OutboxMeasures {
	m := OutboxMeasures{Rows: len(facts.rows)}
	if snap == nil {
		return m
	}
	m.RawDeliveries, m.Effects = len(snap.Deliveries), len(snap.Effects)
	m.InjectedFailures, m.LostAcks = snap.InjectedFailures, snap.LostAcks
	perKey := map[string]int{}
	for _, d := range snap.Deliveries {
		if d.Key != "" { // a keyless delivery is its own effect: nothing absorbed
			perKey[d.Key]++
		}
	}
	for _, n := range perKey {
		m.Absorbed += n - 1
	}
	return m
}

// judgeEffects applies the sink-side rules to one seed's sink snapshot.
// Items: each (event, kind) group of effects (unexpected first, then
// duplicate), each expected message (missing), each sent row (missing under
// its key, unless its message was already reported missing), each conflicting
// key (conflict), each key that disagrees with its body (key_mismatch,
// reported while scanning effects). One violation per item.
//
// Effects are attributed by the body's event_id/kind (sink.attribute), and
// every keyed effect is also cross-checked: the key must parse to the same
// (event, kind). A sender that changed the key between retries therefore
// shows as effect_duplicate (two keys, two effects, one (event, kind)), a
// sent row whose stored key never reached the sink as effect_missing, and
// the malformed key itself as effect_key_mismatch. The sink still answers 200
// for such a delivery (a real provider does not know our key format); only
// this checker judges it. Keyless effects (the naive sender) are skipped, and
// so are unattributable ones, which are already effect_unexpected.
func judgeEffects(exp outboxExpectation, facts outboxFacts, snap sink.Snapshot) []Violation {
	var v []Violation
	groups := map[outboxFact][]sink.Effect{}
	var order []outboxFact
	keys := map[string]bool{}
	mismatched := map[string]bool{}
	for _, e := range snap.Effects {
		if e.Key != "" {
			keys[e.Key] = true
		}
		if e.EventID == "" || e.Kind == "" {
			v = append(v, Violation{KindEffectUnexpected, fmt.Sprintf("sink-effect-%d", e.Seq),
				"effect cannot be attributed to an event and kind (key " + quoteKey(e.Key) + ")"})
			continue
		}
		if e.Key != "" && !mismatched[e.Key] {
			if kev, kk, ok := outbox.ParseIdempotencyKey(e.Key); !ok || kev != e.EventID || kk != e.Kind {
				mismatched[e.Key] = true
				v = append(v, Violation{KindEffectKeyMismatch, "key " + e.Key,
					fmt.Sprintf("effect #%d: body names %s/%s, key does not parse to the same event and kind", e.Seq, e.EventID, e.Kind)})
			}
		}
		f := outboxFact{e.EventID, e.Kind}
		if _, seen := groups[f]; !seen {
			order = append(order, f)
		}
		groups[f] = append(groups[f], e)
	}
	for _, f := range order {
		g := groups[f]
		if why := exp.unexpectedReason(f, facts); why != "" {
			v = append(v, Violation{KindEffectUnexpected, f.subject(), fmt.Sprintf("%d effect(s): %s", len(g), why)})
			continue
		}
		if len(g) > 1 {
			ks := make([]string, len(g))
			for i, e := range g {
				ks[i] = quoteKey(e.Key)
			}
			v = append(v, Violation{KindEffectDuplicate, f.subject(),
				fmt.Sprintf("%d distinct effects (keys %s)", len(g), strings.Join(ks, ", "))})
		}
	}
	want := exp.expected(facts)
	missing := map[outboxFact]bool{}
	for _, f := range exp.orderedFacts(want) {
		if len(groups[f]) == 0 {
			missing[f] = true
			v = append(v, Violation{KindEffectMissing, f.subject(), "no effect at the sink; expected " + want[f]})
		}
	}
	for _, r := range facts.rows {
		f := outboxFact{r.EventID, r.Kind}
		if r.Status != "sent" || keys[r.Key] || missing[f] {
			continue
		}
		v = append(v, Violation{KindEffectMissing, f.subject(),
			fmt.Sprintf("outbox row #%d is sent, but the sink has no effect under its key %s", r.ID, r.Key)})
	}
	seenKey := map[string]bool{}
	for _, c := range snap.Conflicts {
		if seenKey[c.Key] {
			continue
		}
		seenKey[c.Key] = true
		v = append(v, Violation{KindEffectConflict, "key " + c.Key,
			fmt.Sprintf("delivery #%d: same key, different body (first %d bytes, got %d)", c.Seq, len(c.First), len(c.Got))})
	}
	return v
}

func quoteKey(k string) string {
	if k == "" {
		return "none"
	}
	return k
}

// CheckOutbox checks this seed's outbox rows against the history (DB side),
// and with snap != nil also the sink's effects (sink side). delivery enables
// outbox_not_sent and outbox_dead: pass true only when a relay was meant to
// deliver (-outbox). The DB reads share one REPEATABLE READ READ ONLY
// snapshot, so rows, statuses and change_log generations describe the same
// moment.
func CheckOutbox(ctx context.Context, pool *pgxpool.Pool, seed int64, events []Event, snap *sink.Snapshot, delivery bool) (OutboxMeasures, []Violation, error) {
	return checkOutbox(ctx, pool, seedScope(seed), expectOutbox(events), snap, delivery)
}

func checkOutbox(ctx context.Context, pool *pgxpool.Pool, sc changeLogScope, exp outboxExpectation, snap *sink.Snapshot, delivery bool) (OutboxMeasures, []Violation, error) {
	facts, err := readOutboxFacts(ctx, pool, sc)
	if err != nil {
		return OutboxMeasures{}, nil, err
	}
	v := judgeOutboxRows(exp, facts, delivery)
	if snap != nil {
		v = append(v, judgeEffects(exp, facts, *snap)...)
	}
	return measure(facts, snap), v, nil
}

func readOutboxFacts(ctx context.Context, pool *pgxpool.Pool, sc changeLogScope) (outboxFacts, error) {
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return outboxFacts{}, fmt.Errorf("begin outbox snapshot: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // read-only, nothing to commit
	facts := outboxFacts{status: map[string]string{}, applyGen: map[string][]int32{}}
	rows, err := tx.Query(ctx, `
		SELECT i.event_id, i.status,
		       COALESCE(array_agg(DISTINCT cl.generation ORDER BY cl.generation) FILTER (WHERE cl.id IS NOT NULL), '{}')
		FROM inbox i
		LEFT JOIN change_log cl ON cl.inbox_id = i.id AND cl.source = 'apply'
		WHERE left(i.event_id, length($1)) = $1
		GROUP BY i.id`, sc.events)
	if err != nil {
		return outboxFacts{}, fmt.Errorf("outbox check: read inbox: %w", err)
	}
	for rows.Next() {
		var id, status string
		var gens []int32
		if err := rows.Scan(&id, &status, &gens); err != nil {
			rows.Close()
			return outboxFacts{}, fmt.Errorf("outbox check: scan inbox: %w", err)
		}
		facts.status[id], facts.applyGen[id] = status, gens
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return outboxFacts{}, fmt.Errorf("outbox check: read inbox: %w", err)
	}
	rows, err = tx.Query(ctx, `
		SELECT o.id, i.event_id, o.kind, o.generation, o.status, o.idempotency_key
		FROM outbox o JOIN inbox i ON i.id = o.inbox_id
		WHERE left(i.event_id, length($1)) = $1
		ORDER BY o.id`, sc.events)
	if err != nil {
		return outboxFacts{}, fmt.Errorf("outbox check: read outbox: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.ID, &r.EventID, &r.Kind, &r.Generation, &r.Status, &r.Key); err != nil {
			return outboxFacts{}, fmt.Errorf("outbox check: scan outbox: %w", err)
		}
		facts.rows = append(facts.rows, r)
	}
	if err := rows.Err(); err != nil {
		return outboxFacts{}, fmt.Errorf("outbox check: read outbox: %w", err)
	}
	return facts, nil
}

// PendingOutbox counts outbox rows the relay has not finished.
func PendingOutbox(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	var n int
	err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE status = 'pending'`).Scan(&n)
	return n, err
}

// WaitOutboxIdle polls until no outbox row is pending, or the timeout passes
// (then it returns the pending count with timedOut true; the checker reports
// those rows as outbox_not_sent). Call it after WaitIdle: the worker only
// stops enqueueing once the inbox is drained.
func WaitOutboxIdle(ctx context.Context, pool *pgxpool.Pool, timeout time.Duration) (pending int, timedOut bool, err error) {
	deadline := time.Now().Add(timeout)
	for {
		n, err := PendingOutbox(ctx, pool)
		if err != nil {
			return 0, false, fmt.Errorf("count pending outbox rows: %w", err)
		}
		if n == 0 {
			return 0, false, nil
		}
		if time.Now().After(deadline) {
			return n, true, nil
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// OutboxSnapshot is the state the undo phase must leave unchanged: this
// seed's outbox rows (every column, as JSON text) and, with -outbox, the
// sink's effects.
type OutboxSnapshot struct {
	Rows       []string
	Effects    []string
	HasEffects bool
}

// SnapshotOutbox reads this seed's outbox rows, plus the effects of snap if
// it is not nil. Every column is compared, delivery state included: the
// relay is idle by then (WaitOutboxIdle), so any change came from the undo
// phase. If the wait timed out, a moving relay can also change rows; that
// seed already fails with outbox_not_sent.
func SnapshotOutbox(ctx context.Context, pool *pgxpool.Pool, seed int64, snap *sink.Snapshot) (OutboxSnapshot, error) {
	return snapshotOutbox(ctx, pool, seedScope(seed), snap)
}

func snapshotOutbox(ctx context.Context, pool *pgxpool.Pool, sc changeLogScope, snap *sink.Snapshot) (OutboxSnapshot, error) {
	rows, err := pool.Query(ctx, `
		SELECT to_jsonb(o.*)::text
		FROM outbox o JOIN inbox i ON i.id = o.inbox_id
		WHERE left(i.event_id, length($1)) = $1
		ORDER BY o.id`, sc.events)
	if err != nil {
		return OutboxSnapshot{}, fmt.Errorf("snapshot outbox: %w", err)
	}
	defer rows.Close()
	var s OutboxSnapshot
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			return OutboxSnapshot{}, fmt.Errorf("snapshot outbox: %w", err)
		}
		s.Rows = append(s.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return OutboxSnapshot{}, fmt.Errorf("snapshot outbox: %w", err)
	}
	if snap != nil {
		s.HasEffects = true
		for _, e := range snap.Effects {
			s.Effects = append(s.Effects, fmt.Sprintf("#%d key=%s %s/%s %s", e.Seq, quoteKey(e.Key), e.EventID, e.Kind, e.Body))
		}
	}
	return s, nil
}

// GuardedUndo snapshots the outbox (and, if effects returns non-nil, the sink),
// runs the undo step, snapshots again and returns the comparison. It lives
// here, not in cmd/chaos, so a test can drive it with a step that misbehaves:
// a compare call that nobody tests could be deleted unnoticed. effects is
// called once before and once after the step (nil function: no sink). An error
// from the step is returned as is; no comparison is made then.
func GuardedUndo(ctx context.Context, pool *pgxpool.Pool, seed int64, effects func() *sink.Snapshot, step func() error) ([]Violation, error) {
	return guardedUndo(ctx, pool, seedScope(seed), effects, step)
}

func guardedUndo(ctx context.Context, pool *pgxpool.Pool, sc changeLogScope, effects func() *sink.Snapshot, step func() error) ([]Violation, error) {
	snap := func() *sink.Snapshot {
		if effects == nil {
			return nil
		}
		return effects()
	}
	before, err := snapshotOutbox(ctx, pool, sc, snap())
	if err != nil {
		return nil, err
	}
	if err := step(); err != nil {
		return nil, err
	}
	after, err := snapshotOutbox(ctx, pool, sc, snap())
	if err != nil {
		return nil, err
	}
	return CompareOutboxSnapshots(before, after), nil
}

// CompareOutboxSnapshots reports undo_outbox_changed once for the rows and
// once for the effects if they differ, naming the first difference.
func CompareOutboxSnapshots(before, after OutboxSnapshot) []Violation {
	var v []Violation
	if d := firstDiff(before.Rows, after.Rows); d != "" {
		v = append(v, Violation{KindUndoOutboxChanged, "outbox", "outbox rows changed during the undo phase: " + d})
	}
	if before.HasEffects || after.HasEffects {
		if d := firstDiff(before.Effects, after.Effects); d != "" {
			v = append(v, Violation{KindUndoOutboxChanged, "sink", "sink effects changed during the undo phase: " + d})
		}
	}
	return v
}

func firstDiff(a, b []string) string {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return fmt.Sprintf("entry %d was %s, now %s", i+1, a[i], b[i])
		}
	}
	if len(a) != len(b) {
		return fmt.Sprintf("%d entries before, %d after", len(a), len(b))
	}
	return ""
}
