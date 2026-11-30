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
// sink effects beyond what compensation allows (GuardedUndo): an existing row
// may only go from pending/attempts 0 to cancelled for an event that is undone
// after the phase, new rows must be undo_notice, and the only new effects may
// be undo_notice effects appended after the old ones. An email cannot be
// unsent; it can only be withdrawn before anyone claimed it, or retracted.
const KindUndoOutboxChanged = "undo_outbox_changed"

// Compensation kinds (undo compensation UC-c, docs/undo-compensation-plan.md
// D6), reported by CheckCompensation only. Each has its own negative control:
// rules that report the same kind mask each other.
const (
	// KindOutboxBadCancel: a cancelled row whose event is not undone, or that
	// an undo_notice also retracts (a cancelled message was never sent, so
	// there is nothing to retract).
	KindOutboxBadCancel = "outbox_bad_cancel"
	// KindOutboxNotCompensated: an original row of an undone event is still
	// pending. Undo must cancel it (attempts 0) or refuse (attempts > 0), so
	// this state is never valid after an undo. Its own kind, not a bad_cancel
	// sub-case: bad_cancel judges a cancel that happened, this one judges a
	// cancel (or refusal) that did not, and only this rule sees it in a run
	// without a relay (the guard sees no change, the expected retractions
	// cover only sent and dead originals).
	KindOutboxNotCompensated = "outbox_not_compensated"
	// KindOutboxBadRetraction: an undo_notice whose retracts_id does not point
	// at an original row of the same event, or whose payload retracts_key is
	// not that row's key.
	KindOutboxBadRetraction = "outbox_bad_retraction"
	// KindEffectAfterCancel: the sink holds an effect under a cancelled row's
	// key, so the cancel lost a race with a send. The one claim the cancel
	// makes is that this never happens.
	KindEffectAfterCancel = "effect_after_cancel"
	// KindEffectCompensationOrder: a retraction reached the sink before the
	// message it retracts (first effect Seq lower than the original's).
	KindEffectCompensationOrder = "effect_compensation_order"
)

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
	Attempts   int
	// RetractsID and RetractsKey are set on undo_notice rows only (0 and ""
	// otherwise): the row it retracts, and the key its payload names.
	RetractsID  int64
	RetractsKey string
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
// the same message differently. An undo_notice may exist only for an undone
// event whose type produces a message (there must be something to retract);
// any other kind only for a done or undone event of the matching type.
func (exp outboxExpectation) unexpectedReason(f outboxFact, facts outboxFacts) string {
	typ, ok := exp.types[f.EventID]
	switch {
	case f.EventID == "" || f.Kind == "":
		return "cannot be attributed to an event and kind"
	case !ok:
		return "event is not in the generated history"
	case f.Kind == outbox.KindUndoNotice:
		if messageKind(typ) == "" {
			return fmt.Sprintf("undo_notice, but a %s event produces no message to retract", typ)
		}
	case messageKind(typ) != f.Kind:
		return fmt.Sprintf("kind %s, but a %s event produces %q", f.Kind, typ, messageKind(typ))
	}
	switch st, seen := facts.status[f.EventID]; {
	case !seen:
		return "event is not in the inbox"
	case f.Kind == outbox.KindUndoNotice && st != "undone":
		return "undo_notice, but the event is " + st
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
	withdrawn := cancelledUndone(facts)
	for _, f := range exp.orderedFacts(want) {
		if len(groups[f]) == 0 {
			// Model rule (D6): the expectation stays; only a cancelled
			// original of an undone event exempts its effect. A cancel without
			// the undo is outbox_bad_cancel (CheckCompensation), and the
			// missing effect is still reported here.
			if withdrawn[f] {
				continue
			}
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

// cancelledUndone is the set of (event, kind) whose original row is cancelled
// while the event is undone: the one case in which an expected message may
// legitimately have no effect.
func cancelledUndone(facts outboxFacts) map[outboxFact]bool {
	out := map[outboxFact]bool{}
	for _, r := range facts.rows {
		if r.Kind != outbox.KindUndoNotice && r.Status == outbox.StatusCancelled && facts.status[r.EventID] == "undone" {
			out[outboxFact{r.EventID, r.Kind}] = true
		}
	}
	return out
}

// CompensationMeasures are the measured numbers of one seed's compensation:
// what undo did with the outbox, not a verdict.
type CompensationMeasures struct {
	Compensations int // undo_notice rows in scope (retractions enqueued)
	Cancellations int // cancelled original rows in scope
	// RetractionsUnmatched: undo_notice rows whose sent or dead original has
	// no effect at the sink (a dead original that never got through). Not a
	// violation: the retraction is a harmless "disregard that". Always 0
	// without a sink.
	RetractionsUnmatched int
}

// compensationIndex is the row lookups the compensation rules share.
type compensationIndex struct {
	byID      map[int64]outboxRow
	retractor map[int64]outboxRow // original row id -> the undo_notice that retracts it
	// want: (event, undo_notice) facts that must exist, with the reason.
	// Derived from DB status (an undone event whose original is sent or dead),
	// so it is WEAKER, circular like the notice expectation; the changelog_*
	// undo rules check independently that each undone status has paired undo
	// rows.
	want  map[outboxFact]string
	order []outboxFact // want's keys in row id order
}

func indexCompensation(facts outboxFacts) compensationIndex {
	ix := compensationIndex{byID: map[int64]outboxRow{}, retractor: map[int64]outboxRow{}, want: map[outboxFact]string{}}
	for _, r := range facts.rows {
		ix.byID[r.ID] = r
		if r.Kind == outbox.KindUndoNotice && r.RetractsID != 0 {
			if _, seen := ix.retractor[r.RetractsID]; !seen {
				ix.retractor[r.RetractsID] = r
			}
		}
	}
	for _, r := range facts.rows {
		if r.Kind == outbox.KindUndoNotice || facts.status[r.EventID] != "undone" || (r.Status != "sent" && r.Status != "dead") {
			continue
		}
		f := outboxFact{r.EventID, outbox.KindUndoNotice}
		if _, seen := ix.want[f]; !seen {
			ix.order = append(ix.order, f)
			ix.want[f] = fmt.Sprintf("the event is undone and its %s #%d was %s (weaker: derived from DB status)", r.Kind, r.ID, r.Status)
		}
	}
	return ix
}

// badRetraction says why undo_notice row r does not correctly retract an
// original of its own event, "" if it does.
func (ix compensationIndex) badRetraction(r outboxRow) string {
	orig, ok := ix.byID[r.RetractsID]
	switch {
	case r.RetractsID == 0:
		return fmt.Sprintf("undo_notice #%d retracts no row", r.ID)
	case !ok:
		return fmt.Sprintf("undo_notice #%d retracts row #%d, which is not an outbox row of this seed", r.ID, r.RetractsID)
	case orig.Kind == outbox.KindUndoNotice:
		return fmt.Sprintf("undo_notice #%d retracts row #%d, itself an undo_notice", r.ID, orig.ID)
	case orig.EventID != r.EventID:
		return fmt.Sprintf("undo_notice #%d retracts row #%d of event %s", r.ID, orig.ID, orig.EventID)
	case r.RetractsKey != orig.Key:
		return fmt.Sprintf("undo_notice #%d payload retracts_key %s, but row #%d's key is %s", r.ID, quoteKey(r.RetractsKey), orig.ID, orig.Key)
	}
	return ""
}

// judgeCompensationRows applies the DB-side compensation rules: only to
// undo_notice rows, cancelled rows and pending originals of undone events, so
// the forward rules (CheckOutbox, run before the undo phase) are not counted
// twice. Per undo_notice row the first failing rule is reported (unexpected,
// bad retraction, generation, delivery state); per cancelled row, bad_cancel
// at most once; per pending original of an undone event, not_compensated;
// then every expected retraction without a row is outbox_missing. delivery as
// in judgeOutboxRows (it gates only the undo_notice delivery state).
func judgeCompensationRows(exp outboxExpectation, facts outboxFacts, delivery bool) []Violation {
	ix := indexCompensation(facts)
	var v []Violation
	have := map[outboxFact]bool{}
	for _, r := range facts.rows {
		f := outboxFact{r.EventID, r.Kind}
		subj := f.subject()
		switch {
		case r.Kind == outbox.KindUndoNotice:
			have[f] = true
			if why := exp.unexpectedReason(f, facts); why != "" {
				v = append(v, Violation{KindOutboxUnexpected, subj, fmt.Sprintf("outbox row #%d: %s", r.ID, why)})
				continue
			}
			if why := ix.badRetraction(r); why != "" {
				v = append(v, Violation{KindOutboxBadRetraction, subj, why})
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
			// No arm for a cancelled undo_notice: undo never cancels a
			// retraction (UC-b cancels only originals), so it is unreachable
			// here. If one ever appeared, its expected retraction effect would
			// still be reported as effect_missing on the sink side.
			switch r.Status {
			case "pending":
				v = append(v, Violation{KindOutboxNotSent, subj, fmt.Sprintf("outbox row #%d still pending after the wait", r.ID)})
			case "dead":
				v = append(v, Violation{KindOutboxDead, subj,
					fmt.Sprintf("outbox row #%d dead-lettered by the relay (the sink may still have the effect)", r.ID)})
			}
		case r.Status == outbox.StatusCancelled:
			if st := facts.status[r.EventID]; st != "undone" {
				v = append(v, Violation{KindOutboxBadCancel, subj, fmt.Sprintf("outbox row #%d is cancelled, but the event is %s", r.ID, quoteKey(st))})
			} else if ret, ok := ix.retractor[r.ID]; ok {
				v = append(v, Violation{KindOutboxBadCancel, subj,
					fmt.Sprintf("outbox row #%d is cancelled (never sent), but undo_notice #%d retracts it", r.ID, ret.ID)})
			}
		case r.Status == "pending" && facts.status[r.EventID] == "undone":
			// Independent of delivery: whether or not a relay runs, a pending
			// original of an undone event means undo neither cancelled it nor
			// refused. With a relay the guard would also see it sent during
			// the wait; without one, only this rule speaks.
			v = append(v, Violation{KindOutboxNotCompensated, subj,
				fmt.Sprintf("outbox row #%d is still pending (attempts %d), but the event is undone: undo must cancel it (attempts 0) or refuse (attempts > 0)", r.ID, r.Attempts)})
		}
	}
	for _, f := range ix.order {
		if !have[f] {
			v = append(v, Violation{KindOutboxMissing, f.subject(), "no undo_notice row; expected because " + ix.want[f]})
		}
	}
	return v
}

// judgeCompensationEffects applies the sink-side compensation rules and
// counts unmatched retractions. Only undo_notice effects (attributed by body)
// are judged as effects, plus effects under cancelled rows' keys; the forward
// rules judged everything else before the phase, and GuardedUndo makes sure
// nothing else arrived during it. Items, one violation each: each undo_notice
// key that disagrees with its body (key_mismatch); each undo_notice group
// (unexpected, then not expected, then duplicate); each expected retraction
// without an effect (missing); each sent undo_notice row whose key never
// reached the sink (missing, unless already missing); each cancelled row with
// an effect under its key (after_cancel); each retraction whose first effect
// came before its original's (compensation_order); each conflicting
// undo_notice key (conflict).
func judgeCompensationEffects(exp outboxExpectation, facts outboxFacts, snap sink.Snapshot) ([]Violation, int) {
	ix := indexCompensation(facts)
	var v []Violation
	firstSeq := map[outboxFact]int{} // every attributed effect, any kind
	keySeq := map[string]int{}       // every keyed effect
	groups := map[outboxFact][]sink.Effect{}
	var order []outboxFact
	mismatched := map[string]bool{}
	for _, e := range snap.Effects {
		if e.Key != "" {
			if _, seen := keySeq[e.Key]; !seen {
				keySeq[e.Key] = e.Seq
			}
		}
		if e.EventID == "" || e.Kind == "" {
			continue // forward rules (or the guard) report it
		}
		f := outboxFact{e.EventID, e.Kind}
		if s, seen := firstSeq[f]; !seen || e.Seq < s {
			firstSeq[f] = e.Seq
		}
		if e.Kind != outbox.KindUndoNotice {
			continue
		}
		if e.Key != "" && !mismatched[e.Key] {
			if kev, kk, ok := outbox.ParseIdempotencyKey(e.Key); !ok || kev != e.EventID || kk != e.Kind {
				mismatched[e.Key] = true
				v = append(v, Violation{KindEffectKeyMismatch, "key " + e.Key,
					fmt.Sprintf("effect #%d: body names %s/%s, key does not parse to the same event and kind", e.Seq, e.EventID, e.Kind)})
			}
		}
		if _, seen := groups[f]; !seen {
			order = append(order, f)
		}
		groups[f] = append(groups[f], e)
	}
	for _, f := range order {
		g := groups[f]
		why := exp.unexpectedReason(f, facts)
		if _, ok := ix.want[f]; why == "" && !ok {
			why = "no sent or dead original of this event to retract"
		}
		if why != "" {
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
	missing := map[outboxFact]bool{}
	for _, f := range ix.order {
		if len(groups[f]) == 0 {
			missing[f] = true
			v = append(v, Violation{KindEffectMissing, f.subject(), "no retraction effect at the sink; expected because " + ix.want[f]})
		}
	}
	unmatched := 0
	retractionKeys := map[string]bool{}
	for _, r := range facts.rows {
		f := outboxFact{r.EventID, r.Kind}
		switch {
		case r.Kind == outbox.KindUndoNotice:
			retractionKeys[r.Key] = true
			if r.Status == "sent" && keySeq[r.Key] == 0 && !missing[f] {
				v = append(v, Violation{KindEffectMissing, f.subject(),
					fmt.Sprintf("outbox row #%d is sent, but the sink has no effect under its key %s", r.ID, r.Key)})
			}
			if ix.badRetraction(r) != "" {
				continue // reported on the DB side; no original to order against
			}
			orig := ix.byID[r.RetractsID]
			origSeq := firstSeq[outboxFact{orig.EventID, orig.Kind}]
			retrSeq := firstSeq[f]
			switch {
			case origSeq == 0:
				// Only a sent or dead original can be "unmatched" (sent but the
				// sink never saw it, i.e. dead without delivery). A retractor
				// of a cancelled or pending original is a DB-side violation
				// (bad_cancel), not a measure.
				if orig.Status == "sent" || orig.Status == "dead" {
					unmatched++
				}
			case retrSeq != 0 && retrSeq < origSeq:
				v = append(v, Violation{KindEffectCompensationOrder, f.subject(),
					fmt.Sprintf("retraction effect #%d arrived before effect #%d of the %s it retracts (row #%d)", retrSeq, origSeq, orig.Kind, orig.ID)})
			}
		case r.Status == outbox.StatusCancelled:
			if s := keySeq[r.Key]; s != 0 {
				v = append(v, Violation{KindEffectAfterCancel, f.subject(),
					fmt.Sprintf("outbox row #%d is cancelled, but the sink has effect #%d under its key %s", r.ID, s, r.Key)})
			}
		}
	}
	seenKey := map[string]bool{}
	for _, c := range snap.Conflicts {
		_, kk, ok := outbox.ParseIdempotencyKey(c.Key)
		if seenKey[c.Key] || !(retractionKeys[c.Key] || (ok && kk == outbox.KindUndoNotice)) {
			continue
		}
		seenKey[c.Key] = true
		v = append(v, Violation{KindEffectConflict, "key " + c.Key,
			fmt.Sprintf("delivery #%d: same key, different body (first %d bytes, got %d)", c.Seq, len(c.First), len(c.Got))})
	}
	return v, unmatched
}

// CheckCompensation checks what the undo phase did with this seed's outbox
// (docs/undo-compensation-plan.md D6): the retraction and cancel rules only,
// so a forward violation already reported by CheckOutbox is not counted
// again. Call it after the undo phase and, with a relay, after
// WaitOutboxIdle, with snap the sink after that wait (nil without -outbox:
// then only the DB rules run, and delivery should be false). The DB reads
// share one snapshot, as in CheckOutbox.
func CheckCompensation(ctx context.Context, pool *pgxpool.Pool, seed int64, events []Event, snap *sink.Snapshot, delivery bool) (CompensationMeasures, []Violation, error) {
	return checkCompensation(ctx, pool, seedScope(seed), expectOutbox(events), snap, delivery)
}

func checkCompensation(ctx context.Context, pool *pgxpool.Pool, sc changeLogScope, exp outboxExpectation, snap *sink.Snapshot, delivery bool) (CompensationMeasures, []Violation, error) {
	facts, err := readOutboxFacts(ctx, pool, sc)
	if err != nil {
		return CompensationMeasures{}, nil, err
	}
	m, v := judgeCompensation(exp, facts, snap, delivery)
	return m, v, nil
}

// judgeCompensation is CheckCompensation without the database.
func judgeCompensation(exp outboxExpectation, facts outboxFacts, snap *sink.Snapshot, delivery bool) (CompensationMeasures, []Violation) {
	var m CompensationMeasures
	for _, r := range facts.rows {
		switch {
		case r.Kind == outbox.KindUndoNotice:
			m.Compensations++
		case r.Status == outbox.StatusCancelled:
			m.Cancellations++
		}
	}
	v := judgeCompensationRows(exp, facts, delivery)
	if snap != nil {
		ev, unmatched := judgeCompensationEffects(exp, facts, *snap)
		v = append(v, ev...)
		m.RetractionsUnmatched = unmatched
	}
	return m, v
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
		SELECT o.id, i.event_id, o.kind, o.generation, o.status, o.idempotency_key, o.attempts,
		       COALESCE(o.retracts_id, 0), COALESCE(o.payload->>'retracts_key', '')
		FROM outbox o JOIN inbox i ON i.id = o.inbox_id
		WHERE left(i.event_id, length($1)) = $1
		ORDER BY o.id`, sc.events)
	if err != nil {
		return outboxFacts{}, fmt.Errorf("outbox check: read outbox: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r outboxRow
		if err := rows.Scan(&r.ID, &r.EventID, &r.Kind, &r.Generation, &r.Status, &r.Key, &r.Attempts,
			&r.RetractsID, &r.RetractsKey); err != nil {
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

// OutboxSnapshot is what GuardedUndo compares around the undo phase: this
// seed's outbox rows and, with -outbox, the sink's effects and conflicts.
type OutboxSnapshot struct {
	Rows       []OutboxSnapshotRow // in id order
	Effects    []OutboxSnapshotEntry
	Conflicts  []OutboxSnapshotEntry
	HasEffects bool // a sink was snapshotted (Effects and Conflicts are meaningful)
}

// OutboxSnapshotRow is one outbox row as the guard sees it. JSON is every
// column; Rest is every column except status, so the one allowed change (a
// cancel) can be told apart from any other edit. InboxStatus is the status of
// the row's inbox event at snapshot time.
type OutboxSnapshotRow struct {
	ID          int64
	Kind        string
	Status      string
	Attempts    int
	InboxStatus string
	JSON        string
	Rest        string
}

// OutboxSnapshotEntry is one sink effect or conflict: Text identifies it
// (seq, key and the bodies), Kind is the kind it belongs to (an effect's
// attributed kind; a conflict's kind parsed from its key, "" if the key does
// not parse).
type OutboxSnapshotEntry struct {
	Text string
	Kind string
}

// SnapshotOutbox reads this seed's outbox rows, plus the effects and
// conflicts of snap if it is not nil. Rows are compared whole (JSON), except
// that the one allowed change, the cancel, is judged on Rest (every column
// but status) plus InboxStatus; delivery state is part of both. The relay is
// idle by then (WaitOutboxIdle), so any change to an existing row came from
// the undo phase. If the forward wait timed out, cmd/chaos skips the undo
// phase (undo_skipped), so a moving relay is not mistaken for undo.
func SnapshotOutbox(ctx context.Context, pool *pgxpool.Pool, seed int64, snap *sink.Snapshot) (OutboxSnapshot, error) {
	return snapshotOutbox(ctx, pool, seedScope(seed), snap)
}

func snapshotOutbox(ctx context.Context, pool *pgxpool.Pool, sc changeLogScope, snap *sink.Snapshot) (OutboxSnapshot, error) {
	// One statement, so each row and its event's status are read together.
	rows, err := pool.Query(ctx, `
		SELECT o.id, o.kind, o.status, o.attempts, i.status, to_jsonb(o.*)::text, (to_jsonb(o.*) - 'status')::text
		FROM outbox o JOIN inbox i ON i.id = o.inbox_id
		WHERE left(i.event_id, length($1)) = $1
		ORDER BY o.id`, sc.events)
	if err != nil {
		return OutboxSnapshot{}, fmt.Errorf("snapshot outbox: %w", err)
	}
	defer rows.Close()
	var s OutboxSnapshot
	for rows.Next() {
		var r OutboxSnapshotRow
		if err := rows.Scan(&r.ID, &r.Kind, &r.Status, &r.Attempts, &r.InboxStatus, &r.JSON, &r.Rest); err != nil {
			return OutboxSnapshot{}, fmt.Errorf("snapshot outbox: %w", err)
		}
		s.Rows = append(s.Rows, r)
	}
	if err := rows.Err(); err != nil {
		return OutboxSnapshot{}, fmt.Errorf("snapshot outbox: %w", err)
	}
	if snap != nil {
		s.HasEffects = true
		s.Effects, s.Conflicts = sinkEntries(*snap)
	}
	return s, nil
}

// sinkEntries turns a sink snapshot into the guard's comparable entries.
func sinkEntries(snap sink.Snapshot) (effects, conflicts []OutboxSnapshotEntry) {
	for _, e := range snap.Effects {
		effects = append(effects, OutboxSnapshotEntry{
			Text: fmt.Sprintf("#%d key=%s %s/%s %s", e.Seq, quoteKey(e.Key), e.EventID, e.Kind, e.Body),
			Kind: e.Kind,
		})
	}
	for _, c := range snap.Conflicts {
		_, kind, _ := outbox.ParseIdempotencyKey(c.Key)
		conflicts = append(conflicts, OutboxSnapshotEntry{
			Text: fmt.Sprintf("#%d key=%s first=%s got=%s", c.Seq, quoteKey(c.Key), c.First, c.Got),
			Kind: kind,
		})
	}
	return effects, conflicts
}

// GuardedUndo snapshots the outbox (and, if effects returns non-nil, the sink),
// runs the undo step, snapshots again and returns the comparison. It lives
// here, not in cmd/chaos, so a test can drive it with a step that misbehaves:
// a compare call that nobody tests could be deleted unnoticed. effects is
// called once before and once after the step (nil function: no sink). An error
// from the step is returned as is; no comparison is made then.
//
// It also returns the sink snapshot its "after" comparison used (nil without
// a sink), so CheckCompensation judges exactly the sink state the guard saw:
// a fresh snapshot taken later could hold an effect that arrived after the
// guard looked, which neither would then judge.
//
// The step may include waiting for the relay to deliver the retractions: new
// undo_notice rows may change state freely (they did not exist before), and
// their effects are allowed new effects. The guard says only "nothing else
// changed"; whether the retractions and cancels are right is
// CheckCompensation's job.
func GuardedUndo(ctx context.Context, pool *pgxpool.Pool, seed int64, effects func() *sink.Snapshot, step func() error) ([]Violation, *sink.Snapshot, error) {
	return guardedUndo(ctx, pool, seedScope(seed), effects, step)
}

func guardedUndo(ctx context.Context, pool *pgxpool.Pool, sc changeLogScope, effects func() *sink.Snapshot, step func() error) ([]Violation, *sink.Snapshot, error) {
	snap := func() *sink.Snapshot {
		if effects == nil {
			return nil
		}
		return effects()
	}
	before, err := snapshotOutbox(ctx, pool, sc, snap())
	if err != nil {
		return nil, nil, err
	}
	if err := step(); err != nil {
		return nil, nil, err
	}
	afterSink := snap()
	after, err := snapshotOutbox(ctx, pool, sc, afterSink)
	if err != nil {
		return nil, nil, err
	}
	return CompareOutboxSnapshots(before, after), afterSink, nil
}

// CompareOutboxSnapshots reports undo_outbox_changed at most once for the
// rows and once for the sink, naming the first offending difference.
//
// Rows: every row of before must still exist. It may differ only by the
// cancel: status pending -> cancelled at attempts 0, every other column
// identical, not an undo_notice, and its event undone in after. Every row new
// in after must be an undo_notice (in any delivery state).
//
// Sink: before's effects must be a prefix of after's (the sink only appends),
// and every new effect must be an undo_notice; the same for conflicts, where
// a new conflict must be on an undo_notice key. Without the conflict rule, a
// forward key that first conflicted during the phase would be judged by
// nobody: CheckOutbox ran before the phase, and CheckCompensation judges only
// undo_notice keys.
func CompareOutboxSnapshots(before, after OutboxSnapshot) []Violation {
	var v []Violation
	if d := rowsChange(before.Rows, after.Rows); d != "" {
		v = append(v, Violation{KindUndoOutboxChanged, "outbox", "outbox rows changed during the undo phase: " + d})
	}
	if before.HasEffects || after.HasEffects {
		d := appendOnlyChange("effect", before.Effects, after.Effects)
		if d == "" {
			d = appendOnlyChange("conflict", before.Conflicts, after.Conflicts)
		}
		if d != "" {
			v = append(v, Violation{KindUndoOutboxChanged, "sink", "sink changed during the undo phase: " + d})
		}
	}
	return v
}

// allowedCancel says whether b -> a is the one change undo may make to an
// existing row.
func allowedCancel(b, a OutboxSnapshotRow) bool {
	return b.Kind != outbox.KindUndoNotice && b.Status == "pending" && b.Attempts == 0 &&
		a.Status == outbox.StatusCancelled && a.Rest == b.Rest && a.InboxStatus == "undone"
}

func rowsChange(before, after []OutboxSnapshotRow) string {
	byID := make(map[int64]OutboxSnapshotRow, len(after))
	for _, a := range after {
		byID[a.ID] = a
	}
	old := make(map[int64]bool, len(before))
	for _, b := range before {
		old[b.ID] = true
		a, ok := byID[b.ID]
		switch {
		case !ok:
			return fmt.Sprintf("row #%d was %s, now gone", b.ID, b.JSON)
		case a.JSON == b.JSON:
		case allowedCancel(b, a):
		default:
			return fmt.Sprintf("row #%d was %s, now %s (event %s)", b.ID, b.JSON, a.JSON, a.InboxStatus)
		}
	}
	for _, a := range after {
		if !old[a.ID] && a.Kind != outbox.KindUndoNotice {
			return fmt.Sprintf("new row #%d is %s, not an undo_notice: %s", a.ID, a.Kind, a.JSON)
		}
	}
	return ""
}

// appendOnlyChange says how after is not before plus new undo_notice
// entries, "" if it is. what names the entries in the message.
func appendOnlyChange(what string, before, after []OutboxSnapshotEntry) string {
	for i, b := range before {
		if i >= len(after) {
			return fmt.Sprintf("%d %ss before, %d after", len(before), what, len(after))
		}
		if after[i].Text != b.Text {
			return fmt.Sprintf("%s %d was %s, now %s", what, i+1, b.Text, after[i].Text)
		}
	}
	for _, a := range after[len(before):] {
		if a.Kind != outbox.KindUndoNotice {
			return fmt.Sprintf("new %s %s is not an undo_notice", what, a.Text)
		}
	}
	return ""
}
