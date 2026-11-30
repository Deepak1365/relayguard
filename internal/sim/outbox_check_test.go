package sim

import (
	"strings"
	"testing"

	"github.com/Deepak1365/relayguard/internal/outbox"
	"github.com/Deepak1365/relayguard/internal/sink"
)

// Canned data for the outbox rules. History in true order:
//
//	e1 customer.created  -> welcome (model)
//	e2 invoice.paid      -> receipt (model)
//	e3 sub created       -> notice (inbox done)
//	e4 sub updated       -> stale in the DB: no notice
//	e5 sub updated       -> notice (inbox done; also the model cross-check: last event of sub_1)
func cannedHistory() []Event {
	return []Event{
		{ID: "e1", Type: "customer.created", ObjectID: "cus_1"},
		{ID: "e2", Type: "invoice.paid", ObjectID: "in_1"},
		{ID: "e3", Type: "customer.subscription.created", ObjectID: "sub_1"},
		{ID: "e4", Type: "customer.subscription.updated", ObjectID: "sub_1"},
		{ID: "e5", Type: "customer.subscription.updated", ObjectID: "sub_1"},
	}
}

// cannedFacts is the clean database side: every message sent at generation 0.
func cannedFacts() outboxFacts {
	f := outboxFacts{
		status:   map[string]string{"e1": "done", "e2": "done", "e3": "done", "e4": "stale", "e5": "done"},
		applyGen: map[string][]int32{"e1": {0}, "e2": {0}, "e3": {0}, "e4": {}, "e5": {0}},
	}
	for i, m := range []struct{ ev, kind string }{
		{"e1", outbox.KindWelcomeEmail}, {"e2", outbox.KindReceiptEmail},
		{"e3", outbox.KindSubscriptionNotice}, {"e5", outbox.KindSubscriptionNotice},
	} {
		f.rows = append(f.rows, outboxRow{ID: int64(i + 1), EventID: m.ev, Kind: m.kind, Status: "sent",
			Key: outbox.IdempotencyKey(m.ev, m.kind)})
	}
	return f
}

// cannedSnap is the clean sink side: one effect per sent row, under its key.
func cannedSnap(f outboxFacts) sink.Snapshot {
	var s sink.Snapshot
	for i, r := range f.rows {
		s.Effects = append(s.Effects, sink.Effect{Seq: i + 1, Key: r.Key, EventID: r.EventID, Kind: r.Kind, Body: []byte("{}")})
		s.Deliveries = append(s.Deliveries, sink.Delivery{Seq: i + 1, Key: r.Key, EventID: r.EventID, Kind: r.Kind})
	}
	return s
}

func rowOf(f *outboxFacts, ev string) *outboxRow {
	for i := range f.rows {
		if f.rows[i].EventID == ev {
			return &f.rows[i]
		}
	}
	return nil
}

func dropRow(f *outboxFacts, ev string) {
	var keep []outboxRow
	for _, r := range f.rows {
		if r.EventID != ev {
			keep = append(keep, r)
		}
	}
	f.rows = keep
}

// Positive control: without it, every negative control below could pass
// because the rules report everything.
func TestJudgeOutboxClean(t *testing.T) {
	exp, f := expectOutbox(cannedHistory()), cannedFacts()
	wantViolations(t, judgeOutboxRows(exp, f, true))
	wantViolations(t, judgeEffects(exp, f, cannedSnap(f)))
}

// One control per DB-side rule. Each case damages the clean data in one way
// and must produce exactly one violation of exactly that kind.
func TestJudgeOutboxRowControls(t *testing.T) {
	cases := []struct {
		name     string
		damage   func(f *outboxFacts)
		delivery bool
		want     string
		detail   string
	}{
		{"missing welcome (model)", func(f *outboxFacts) { dropRow(f, "e1") }, true,
			"outbox_missing e1/welcome_email", "from the model"},
		{"missing notice (inbox done)", func(f *outboxFacts) { dropRow(f, "e3") }, true,
			"outbox_missing e3/subscription_notice", "inbox status done"},
		// The circular case: the system calls the subscription's last event
		// stale and sends nothing. Only the model cross-check sees it.
		{"missing notice (model cross-check)", func(f *outboxFacts) { f.status["e5"] = "stale"; dropRow(f, "e5") }, true,
			"outbox_missing e5/subscription_notice", "model cross-check"},
		{"unexpected: stale event", func(f *outboxFacts) {
			f.rows = append(f.rows, outboxRow{ID: 9, EventID: "e4", Kind: outbox.KindSubscriptionNotice, Status: "sent"})
		}, true, "outbox_unexpected e4/subscription_notice", "event is stale"},
		{"unexpected: not in history (poison)", func(f *outboxFacts) {
			f.status["evt_s1_poison_0"] = "dead"
			f.rows = append(f.rows, outboxRow{ID: 9, EventID: "evt_s1_poison_0", Kind: outbox.KindWelcomeEmail, Status: "sent"})
		}, true, "outbox_unexpected evt_s1_poison_0/welcome_email", "not in the generated history"},
		{"unexpected: wrong kind", func(f *outboxFacts) {
			f.rows = append(f.rows, outboxRow{ID: 9, EventID: "e2", Kind: outbox.KindWelcomeEmail, Status: "sent"})
		}, true, "outbox_unexpected e2/welcome_email", "invoice.paid event produces"},
		{"bad generation", func(f *outboxFacts) { rowOf(f, "e2").Generation = 1 }, true,
			"outbox_bad_generation e2/receipt_email", "generation 1"},
		{"bad generation: apply rows in two generations", func(f *outboxFacts) { f.applyGen["e2"] = []int32{0, 1} }, true,
			"outbox_bad_generation e2/receipt_email", "[0 1]"},
		{"not sent", func(f *outboxFacts) { rowOf(f, "e3").Status = "pending" }, true,
			"outbox_not_sent e3/subscription_notice", "still pending"},
		{"dead", func(f *outboxFacts) { rowOf(f, "e3").Status = "dead" }, true,
			"outbox_dead e3/subscription_notice", "may still have the effect"},
		// First failing rule per row: a stale event's pending row is
		// unexpected, not also not_sent.
		{"first rule wins", func(f *outboxFacts) {
			f.rows = append(f.rows, outboxRow{ID: 9, EventID: "e4", Kind: outbox.KindSubscriptionNotice, Status: "pending", Generation: 3})
		}, true, "outbox_unexpected e4/subscription_notice", "event is stale"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := cannedFacts()
			c.damage(&f)
			got := judgeOutboxRows(expectOutbox(cannedHistory()), f, c.delivery)
			wantViolations(t, got, c.want)
			if !strings.Contains(got[0].Detail, c.detail) {
				t.Errorf("detail %q, want it to contain %q", got[0].Detail, c.detail)
			}
		})
	}
}

// Without -outbox no relay runs, so pending and dead rows are not judged.
func TestJudgeOutboxDeliveryRulesNeedOutbox(t *testing.T) {
	f := cannedFacts()
	rowOf(&f, "e1").Status = "pending"
	rowOf(&f, "e2").Status = "dead"
	wantViolations(t, judgeOutboxRows(expectOutbox(cannedHistory()), f, false))
}

// One control per sink-side rule.
func TestJudgeEffectsControls(t *testing.T) {
	cases := []struct {
		name   string
		damage func(f *outboxFacts, s *sink.Snapshot)
		want   string
		detail string
	}{
		{"missing effect", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects[:1], s.Effects[2:]...) // drop e2's
		}, "effect_missing e2/receipt_email", "no effect at the sink"},
		// The row says sent, the (event, kind) has an effect, but not under
		// the row's key.
		{"sent row's key absent", func(f *outboxFacts, s *sink.Snapshot) {
			f.rows[1].Key = "rg:row-only" // the effect keeps its well-formed key
		}, "effect_missing e2/receipt_email", "no effect under its key"},
		// Two effects for one (event, kind). Synthetic: a real sink keeps one
		// effect per key; the 9e key-per-attempt shape (which also trips
		// effect_key_mismatch) is in TestJudgeEffectsKeyMismatch.
		{"duplicate", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: outbox.IdempotencyKey("e1", outbox.KindWelcomeEmail), EventID: "e1", Kind: outbox.KindWelcomeEmail})
		}, "effect_duplicate e1/welcome_email", "2 distinct effects"},
		{"keyless duplicate", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, EventID: "e1", Kind: outbox.KindWelcomeEmail})
		}, "effect_duplicate e1/welcome_email", "none"},
		{"unexpected: stale event", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: outbox.IdempotencyKey("e4", outbox.KindSubscriptionNotice), EventID: "e4", Kind: outbox.KindSubscriptionNotice})
		}, "effect_unexpected e4/subscription_notice", "event is stale"},
		{"unexpected: unattributed", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: "garbage"})
		}, "effect_unexpected sink-effect-9", "cannot be attributed"},
		{"conflict", func(f *outboxFacts, s *sink.Snapshot) {
			k := f.rows[0].Key
			s.Conflicts = append(s.Conflicts, sink.Conflict{Seq: 9, Key: k, First: []byte("{}"), Got: []byte("{ }")},
				sink.Conflict{Seq: 10, Key: k, First: []byte("{}"), Got: []byte("{  }")})
		}, "effect_conflict key " + outbox.IdempotencyKey("e1", outbox.KindWelcomeEmail), "different body"},
		// First rule per group: two effects for a stale event are unexpected,
		// not also duplicate. Synthetic: same well-formed key twice so that only
		// the group rules fire.
		{"first rule wins", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: outbox.IdempotencyKey("e4", outbox.KindSubscriptionNotice), EventID: "e4", Kind: outbox.KindSubscriptionNotice},
				sink.Effect{Seq: 10, Key: outbox.IdempotencyKey("e4", outbox.KindSubscriptionNotice), EventID: "e4", Kind: outbox.KindSubscriptionNotice})
		}, "effect_unexpected e4/subscription_notice", "2 effect(s)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := cannedFacts()
			s := cannedSnap(f)
			c.damage(&f, &s)
			got := judgeEffects(expectOutbox(cannedHistory()), f, s)
			wantViolations(t, got, c.want)
			if !strings.Contains(got[0].Detail, c.detail) {
				t.Errorf("detail %q, want it to contain %q", got[0].Detail, c.detail)
			}
		})
	}
}

// The key/body cross-check (Final polish FP-b): exact violation lists, one
// per key. Each damaged case is also an effect for a real, expected message,
// so no other rule fires except where stated.
func TestJudgeEffectsKeyMismatch(t *testing.T) {
	welcomeKey := outbox.IdempotencyKey("e1", outbox.KindWelcomeEmail)
	cases := []struct {
		name   string
		damage func(f *outboxFacts, s *sink.Snapshot)
		want   []string
	}{
		{"match is clean", func(f *outboxFacts, s *sink.Snapshot) {}, nil},
		{"keyless is skipped", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects[0].Key = ""
			f.rows[0].Status = "pending" // the sent-row rule would look for the key
		}, nil},
		{"key names another event", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects[0].Key = outbox.IdempotencyKey("e2", outbox.KindWelcomeEmail)
			f.rows[0].Key = s.Effects[0].Key
		}, []string{"effect_key_mismatch key " + outbox.IdempotencyKey("e2", outbox.KindWelcomeEmail)}},
		{"same event, different kind", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects[0].Key = outbox.IdempotencyKey("e1", outbox.KindReceiptEmail)
			f.rows[0].Key = s.Effects[0].Key
		}, []string{"effect_key_mismatch key " + outbox.IdempotencyKey("e1", outbox.KindReceiptEmail)}},
		{"unparsable key", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects[0].Key = welcomeKey + ":1700000000" // the 9e red proof's shape
			f.rows[0].Key = s.Effects[0].Key
		}, []string{"effect_key_mismatch key " + welcomeKey + ":1700000000"}},
		{"key per attempt (9e shape)", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: welcomeKey + ":1700000001", EventID: "e1", Kind: outbox.KindWelcomeEmail})
		}, []string{
			"effect_duplicate e1/welcome_email",
			"effect_key_mismatch key " + welcomeKey + ":1700000001",
		}},
		// Synthetic: a real sink holds one effect per key; this pins the
		// per-key dedupe.
		{"one violation per key", func(f *outboxFacts, s *sink.Snapshot) {
			bad := outbox.IdempotencyKey("e2", outbox.KindWelcomeEmail)
			s.Effects[0].Key = bad
			f.rows[0].Key = bad
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: bad, EventID: "e1", Kind: outbox.KindWelcomeEmail})
		}, []string{
			"effect_duplicate e1/welcome_email",
			"effect_key_mismatch key " + outbox.IdempotencyKey("e2", outbox.KindWelcomeEmail),
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := cannedFacts()
			s := cannedSnap(f)
			c.damage(&f, &s)
			wantViolations(t, judgeEffects(expectOutbox(cannedHistory()), f, s), c.want...)
		})
	}
}

// Raw deliveries and absorbed duplicates are measured, never judged: a key
// delivered 3 times absorbed 2; keyless deliveries absorb nothing.
func TestMeasureOutbox(t *testing.T) {
	f := cannedFacts()
	s := sink.Snapshot{InjectedFailures: 4, LostAcks: 2}
	for _, k := range []string{"k1", "k1", "k1", "k2", "", ""} {
		s.Deliveries = append(s.Deliveries, sink.Delivery{Key: k})
	}
	s.Effects = make([]sink.Effect, 4)
	got := measure(f, &s)
	want := OutboxMeasures{Rows: 4, RawDeliveries: 6, Effects: 4, Absorbed: 2, InjectedFailures: 4, LostAcks: 2}
	if got != want {
		t.Errorf("measure = %+v, want %+v", got, want)
	}
	if got := measure(f, nil); got != (OutboxMeasures{Rows: 4}) {
		t.Errorf("measure without sink = %+v", got)
	}
}

// The checker inspects possibly corrupt state: empty or inconsistent inputs
// must give violations, never a panic.
func TestJudgeOutboxNoPanicOnCorruptState(t *testing.T) {
	rows := []outboxRow{{ID: 1, EventID: "e1", Kind: "welcome_email", Status: "sent"}, {ID: 2}}
	judgeOutboxRows(outboxExpectation{}, outboxFacts{rows: rows}, true)
	judgeOutboxRows(expectOutbox(nil), outboxFacts{}, true)
	judgeEffects(outboxExpectation{}, outboxFacts{rows: rows},
		sink.Snapshot{Effects: []sink.Effect{{}}, Conflicts: []sink.Conflict{{}}})
	got := judgeOutboxRows(expectOutbox(cannedHistory()), outboxFacts{rows: rows}, true)
	if len(got) == 0 {
		t.Error("rows for events missing from the inbox read gave no violations")
	}
}

func TestExpectOutbox(t *testing.T) {
	exp := expectOutbox(cannedHistory())
	if len(exp.model) != 2 || !exp.model[outboxFact{"e1", "welcome_email"}] || !exp.model[outboxFact{"e2", "receipt_email"}] {
		t.Errorf("model facts %v", exp.model)
	}
	if len(exp.lastSub) != 1 || exp.lastSub[outboxFact{"e5", "subscription_notice"}] != "sub_1" {
		t.Errorf("last-subscription facts %v", exp.lastSub)
	}
}

// The narrowed undo guard (UC-c): one allowed change to an existing row (the
// cancel), new rows and effects only of kind undo_notice. Synthetic snapshots;
// each case changes one thing.
func TestCompareOutboxSnapshots(t *testing.T) {
	base := func() OutboxSnapshot {
		return OutboxSnapshot{
			Rows: []OutboxSnapshotRow{
				{ID: 1, Kind: outbox.KindWelcomeEmail, Status: "sent", Attempts: 1, InboxStatus: "done", JSON: "r1-sent", Rest: "r1"},
				{ID: 2, Kind: outbox.KindReceiptEmail, Status: "pending", Attempts: 0, InboxStatus: "done", JSON: "r2-pending", Rest: "r2"},
			},
			Effects:    []OutboxSnapshotEntry{{Text: "x", Kind: outbox.KindWelcomeEmail}},
			HasEffects: true,
		}
	}
	// cancel turns row 2 into a cancel; the event is undone afterwards.
	cancel := func(s *OutboxSnapshot) {
		s.Rows[1].Status, s.Rows[1].JSON, s.Rows[1].InboxStatus = outbox.StatusCancelled, "r2-cancelled", "undone"
	}
	cases := []struct {
		name   string
		change func(s *OutboxSnapshot)
		before func(s *OutboxSnapshot) // optional change to the baseline
		want   []string
	}{
		{"unchanged", func(s *OutboxSnapshot) {}, nil, nil},
		{"allowed cancel", cancel, nil, nil},
		{"cancel, event not undone", func(s *OutboxSnapshot) { cancel(s); s.Rows[1].InboxStatus = "done" }, nil,
			[]string{"undo_outbox_changed outbox"}},
		{"cancel with another column changed", func(s *OutboxSnapshot) { cancel(s); s.Rows[1].Rest = "r2 edited" }, nil,
			[]string{"undo_outbox_changed outbox"}},
		{"cancel of a claimed row", cancel, func(s *OutboxSnapshot) { s.Rows[1].Attempts = 1 },
			[]string{"undo_outbox_changed outbox"}},
		{"cancel of an undo_notice", cancel, func(s *OutboxSnapshot) { s.Rows[1].Kind = outbox.KindUndoNotice },
			[]string{"undo_outbox_changed outbox"}},
		{"pending -> sent", func(s *OutboxSnapshot) {
			s.Rows[1].Status, s.Rows[1].JSON, s.Rows[1].InboxStatus = "sent", "r2-sent", "undone"
		}, nil, []string{"undo_outbox_changed outbox"}},
		{"payload edit", func(s *OutboxSnapshot) { s.Rows[0].JSON, s.Rows[0].Rest = "r1-sent x", "r1 x" }, nil,
			[]string{"undo_outbox_changed outbox"}},
		{"row gone", func(s *OutboxSnapshot) { s.Rows = s.Rows[:1] }, nil, []string{"undo_outbox_changed outbox"}},
		{"new undo_notice row (any state)", func(s *OutboxSnapshot) {
			s.Rows = append(s.Rows, OutboxSnapshotRow{ID: 3, Kind: outbox.KindUndoNotice, Status: "sent", Attempts: 2, JSON: "r3"})
		}, nil, nil},
		{"new non-retraction row", func(s *OutboxSnapshot) {
			s.Rows = append(s.Rows, OutboxSnapshotRow{ID: 3, Kind: outbox.KindWelcomeEmail, Status: "pending", JSON: "r3"})
		}, nil, []string{"undo_outbox_changed outbox"}},
		{"new undo_notice effect", func(s *OutboxSnapshot) {
			s.Effects = append(s.Effects, OutboxSnapshotEntry{Text: "y", Kind: outbox.KindUndoNotice})
		}, nil, nil},
		{"new non-retraction effect", func(s *OutboxSnapshot) {
			s.Effects = append(s.Effects, OutboxSnapshotEntry{Text: "y", Kind: outbox.KindWelcomeEmail})
		}, nil, []string{"undo_outbox_changed sink"}},
		{"old effect changed", func(s *OutboxSnapshot) { s.Effects[0].Text = "x2" }, nil, []string{"undo_outbox_changed sink"}},
		{"old effect gone", func(s *OutboxSnapshot) { s.Effects = nil }, nil, []string{"undo_outbox_changed sink"}},
		{"new conflict on an undo_notice key", func(s *OutboxSnapshot) {
			s.Conflicts = append(s.Conflicts, OutboxSnapshotEntry{Text: "c", Kind: outbox.KindUndoNotice})
		}, nil, nil},
		// A forward key first conflicting during the phase: CheckOutbox ran
		// before it and CheckCompensation judges only undo_notice keys, so
		// only the guard can see it.
		{"new conflict on a forward key", func(s *OutboxSnapshot) {
			s.Conflicts = append(s.Conflicts, OutboxSnapshotEntry{Text: "c", Kind: outbox.KindWelcomeEmail})
		}, nil, []string{"undo_outbox_changed sink"}},
		{"new conflict on an unparsable key", func(s *OutboxSnapshot) {
			s.Conflicts = append(s.Conflicts, OutboxSnapshotEntry{Text: "c"})
		}, nil, []string{"undo_outbox_changed sink"}},
		{"old conflict gone", func(s *OutboxSnapshot) { s.Conflicts = nil },
			func(s *OutboxSnapshot) {
				s.Conflicts = []OutboxSnapshotEntry{{Text: "c0", Kind: outbox.KindWelcomeEmail}}
			},
			[]string{"undo_outbox_changed sink"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before, after := base(), base()
			if c.before != nil {
				c.before(&before)
				c.before(&after)
			}
			c.change(&after)
			wantViolations(t, CompareOutboxSnapshots(before, after), c.want...)
		})
	}
}

// compCanned is a fully compensated undo on top of cannedFacts:
//
//	e1 welcome  sent           -> undone, retraction #11 sent
//	e2 receipt  dead           -> undone, retraction #12 sent (the dead row
//	                              still reached the sink: lost ack)
//	e3 notice   pending/0      -> undone, cancelled, no retraction, no effect
//	e5 notice   sent           -> done, untouched
//
// The sink has the originals (seq 1-3) and then the retractions (seq 4-5).
func compCanned() (outboxFacts, sink.Snapshot) {
	f := cannedFacts()
	f.status["e1"], f.status["e2"], f.status["e3"] = "undone", "undone", "undone"
	rowOf(&f, "e2").Status = "dead"
	r3 := rowOf(&f, "e3")
	r3.Status = outbox.StatusCancelled
	for i, ev := range []string{"e1", "e2"} {
		orig := *rowOf(&f, ev)
		f.rows = append(f.rows, outboxRow{ID: int64(11 + i), EventID: ev, Kind: outbox.KindUndoNotice, Status: "sent",
			Key: outbox.IdempotencyKey(ev, outbox.KindUndoNotice), RetractsID: orig.ID, RetractsKey: orig.Key})
	}
	var s sink.Snapshot
	seq := 0
	add := func(ev, kind string) {
		seq++
		k := outbox.IdempotencyKey(ev, kind)
		s.Effects = append(s.Effects, sink.Effect{Seq: seq, Key: k, EventID: ev, Kind: kind, Body: []byte("{}")})
		s.Deliveries = append(s.Deliveries, sink.Delivery{Seq: seq, Key: k, EventID: ev, Kind: kind})
	}
	add("e1", outbox.KindWelcomeEmail)
	add("e2", outbox.KindReceiptEmail)
	add("e5", outbox.KindSubscriptionNotice)
	add("e1", outbox.KindUndoNotice)
	add("e2", outbox.KindUndoNotice)
	return f, s
}

func rowByID(f *outboxFacts, id int64) *outboxRow {
	for i := range f.rows {
		if f.rows[i].ID == id {
			return &f.rows[i]
		}
	}
	return nil
}

func dropEffect(s *sink.Snapshot, ev, kind string) {
	var keep []sink.Effect
	for _, e := range s.Effects {
		if e.EventID != ev || e.Kind != kind {
			keep = append(keep, e)
		}
	}
	s.Effects = keep
}

// The compensation rules (UC-c, plan D6) on synthetic facts: exact violation
// lists. The first case is the positive control; each other case damages
// the fully compensated state in one way.
func TestJudgeCompensation(t *testing.T) {
	undoKey := func(ev string) string { return outbox.IdempotencyKey(ev, outbox.KindUndoNotice) }
	cases := []struct {
		name      string
		damage    func(f *outboxFacts, s *sink.Snapshot)
		delivery  bool
		want      []string
		unmatched int
	}{
		{"fully compensated is clean", func(f *outboxFacts, s *sink.Snapshot) {}, true, nil, 0},
		{"retraction for sent original missing", func(f *outboxFacts, s *sink.Snapshot) {
			f.rows = f.rows[:len(f.rows)-2]
			f.rows = append(f.rows, outboxRow{ID: 12, EventID: "e2", Kind: outbox.KindUndoNotice, Status: "sent",
				Key: undoKey("e2"), RetractsID: 2, RetractsKey: rowOf(f, "e2").Key})
			dropEffect(s, "e1", outbox.KindUndoNotice)
		}, true, []string{"outbox_missing e1/undo_notice", "effect_missing e1/undo_notice"}, 0},
		{"retraction for dead original missing", func(f *outboxFacts, s *sink.Snapshot) {
			f.rows = f.rows[:len(f.rows)-1]
			dropEffect(s, "e2", outbox.KindUndoNotice)
		}, true, []string{"outbox_missing e2/undo_notice", "effect_missing e2/undo_notice"}, 0},
		{"retraction row sent, no effect", func(f *outboxFacts, s *sink.Snapshot) {
			dropEffect(s, "e1", outbox.KindUndoNotice)
		}, true, []string{"effect_missing e1/undo_notice"}, 0},
		{"retraction row not sent", func(f *outboxFacts, s *sink.Snapshot) { rowByID(f, 11).Status = "pending" }, true,
			[]string{"outbox_not_sent e1/undo_notice"}, 0},
		{"retraction row dead", func(f *outboxFacts, s *sink.Snapshot) { rowByID(f, 11).Status = "dead" }, true,
			[]string{"outbox_dead e1/undo_notice"}, 0},
		{"retraction bad generation", func(f *outboxFacts, s *sink.Snapshot) { rowByID(f, 11).Generation = 1 }, true,
			[]string{"outbox_bad_generation e1/undo_notice"}, 0},
		{"retraction row for a non-undone event", func(f *outboxFacts, s *sink.Snapshot) {
			orig := rowOf(f, "e5")
			f.rows = append(f.rows, outboxRow{ID: 13, EventID: "e5", Kind: outbox.KindUndoNotice, Status: "pending",
				Key: undoKey("e5"), RetractsID: orig.ID, RetractsKey: orig.Key})
		}, true, []string{"outbox_unexpected e5/undo_notice"}, 0},
		{"retraction effect for a non-undone event", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: undoKey("e5"), EventID: "e5", Kind: outbox.KindUndoNotice})
		}, true, []string{"effect_unexpected e5/undo_notice"}, 0},
		{"bad cancel: event not undone", func(f *outboxFacts, s *sink.Snapshot) { f.status["e3"] = "done" }, true,
			[]string{"outbox_bad_cancel e3/subscription_notice"}, 0},
		// The retraction row stays pending and undelivered (delivery rules
		// off), so only the cancel rule speaks. Its cancelled original never
		// reached the sink, but that is not counted as unmatched: only sent
		// or dead originals can be (N4).
		{"bad cancel: cancelled row also retracted", func(f *outboxFacts, s *sink.Snapshot) {
			orig := rowOf(f, "e3")
			f.rows = append(f.rows, outboxRow{ID: 13, EventID: "e3", Kind: outbox.KindUndoNotice, Status: "pending",
				Key: undoKey("e3"), RetractsID: orig.ID, RetractsKey: orig.Key})
		}, false, []string{"outbox_bad_cancel e3/subscription_notice"}, 0},
		// B1: undo marked e3 undone but neither cancelled its never-claimed
		// original nor refused. No relay is needed to see it (delivery off),
		// and nothing else reports it: e3 expects no retraction (its original
		// is not sent or dead) and it is not cancelled.
		{"not compensated: undone event's original left pending (attempts 0)", func(f *outboxFacts, s *sink.Snapshot) {
			rowOf(f, "e3").Status = "pending"
		}, false, []string{"outbox_not_compensated e3/subscription_notice"}, 0},
		{"not compensated: undone event's original pending in flight (attempts 1)", func(f *outboxFacts, s *sink.Snapshot) {
			r := rowOf(f, "e3")
			r.Status, r.Attempts = "pending", 1
		}, true, []string{"outbox_not_compensated e3/subscription_notice"}, 0},
		// A pending original of an event that is NOT undone is the forward
		// rules' business (outbox_not_sent), not compensation's.
		{"pending original of a done event is not judged here", func(f *outboxFacts, s *sink.Snapshot) {
			rowOf(f, "e5").Status = "pending"
		}, true, nil, 0},
		// S1: e3 is undone and its original cancelled, so there is nothing to
		// retract; a retraction effect for it is unexpected even though
		// unexpectedReason allows an undo_notice for an undone e3.
		{"retraction effect for a cancelled original", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: undoKey("e3"), EventID: "e3", Kind: outbox.KindUndoNotice})
		}, true, []string{"effect_unexpected e3/undo_notice"}, 0},
		{"bad retraction: points at another event's row", func(f *outboxFacts, s *sink.Snapshot) {
			rowByID(f, 11).RetractsID = rowOf(f, "e5").ID
		}, true, []string{"outbox_bad_retraction e1/undo_notice"}, 0},
		{"bad retraction: points at no row", func(f *outboxFacts, s *sink.Snapshot) { rowByID(f, 11).RetractsID = 99 }, true,
			[]string{"outbox_bad_retraction e1/undo_notice"}, 0},
		{"bad retraction: retracts nothing", func(f *outboxFacts, s *sink.Snapshot) { rowByID(f, 11).RetractsID = 0 }, true,
			[]string{"outbox_bad_retraction e1/undo_notice"}, 0},
		{"bad retraction: points at an undo_notice", func(f *outboxFacts, s *sink.Snapshot) {
			r := rowByID(f, 11)
			r.RetractsID, r.RetractsKey = 12, undoKey("e2")
		}, true, []string{"outbox_bad_retraction e1/undo_notice"}, 0},
		{"bad retraction: wrong retracts_key", func(f *outboxFacts, s *sink.Snapshot) {
			rowByID(f, 11).RetractsKey = outbox.IdempotencyKey("e1", outbox.KindReceiptEmail)
		}, true, []string{"outbox_bad_retraction e1/undo_notice"}, 0},
		{"effect under a cancelled key", func(f *outboxFacts, s *sink.Snapshot) {
			k := rowOf(f, "e3").Key
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: k, EventID: "e3", Kind: outbox.KindSubscriptionNotice})
		}, true, []string{"effect_after_cancel e3/subscription_notice"}, 0},
		{"retraction before its original", func(f *outboxFacts, s *sink.Snapshot) {
			for i := range s.Effects {
				switch {
				case s.Effects[i].EventID == "e1" && s.Effects[i].Kind == outbox.KindWelcomeEmail:
					s.Effects[i].Seq = 7
				case s.Effects[i].EventID == "e1":
					s.Effects[i].Seq = 6
				}
			}
		}, true, []string{"effect_compensation_order e1/undo_notice"}, 0},
		{"original never reached the sink", func(f *outboxFacts, s *sink.Snapshot) {
			dropEffect(s, "e2", outbox.KindReceiptEmail)
		}, true, nil, 1},
		// Synthetic: a real sink keeps one effect per key.
		{"duplicate retraction effect", func(f *outboxFacts, s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: undoKey("e1"), EventID: "e1", Kind: outbox.KindUndoNotice})
		}, true, []string{"effect_duplicate e1/undo_notice"}, 0},
		{"retraction key does not match its body", func(f *outboxFacts, s *sink.Snapshot) {
			bad := undoKey("e1") + ":1700000000"
			rowByID(f, 11).Key = bad
			for i := range s.Effects {
				if s.Effects[i].EventID == "e1" && s.Effects[i].Kind == outbox.KindUndoNotice {
					s.Effects[i].Key = bad
				}
			}
		}, true, []string{"effect_key_mismatch key " + undoKey("e1") + ":1700000000"}, 0},
		{"conflict on a retraction key", func(f *outboxFacts, s *sink.Snapshot) {
			s.Conflicts = append(s.Conflicts, sink.Conflict{Seq: 9, Key: undoKey("e1"), First: []byte("{}"), Got: []byte("{ }")})
		}, true, []string{"effect_conflict key " + undoKey("e1")}, 0},
		// Forward conflicts are CheckOutbox's: not counted twice.
		{"conflict on an original key is not judged here", func(f *outboxFacts, s *sink.Snapshot) {
			s.Conflicts = append(s.Conflicts, sink.Conflict{Seq: 9, Key: rowOf(f, "e5").Key, First: []byte("{}"), Got: []byte("{ }")})
		}, true, nil, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, s := compCanned()
			c.damage(&f, &s)
			m, got := judgeCompensation(expectOutbox(cannedHistory()), f, &s, c.delivery)
			wantViolations(t, got, c.want...)
			if m.RetractionsUnmatched != c.unmatched {
				t.Errorf("retractions_unmatched %d, want %d", m.RetractionsUnmatched, c.unmatched)
			}
		})
	}
}

// N1: an undo_notice for an event whose type produces no message is
// unexpected with its own reason (not the generic kind mismatch), on both
// sides. Synthetic history: e6 is a made-up no-message event, undone.
func TestJudgeCompensationNoMessageType(t *testing.T) {
	hist := append(cannedHistory(), Event{ID: "e6", Type: "test.poison", ObjectID: "x"})
	const reason = "produces no message to retract"
	undoKey := outbox.IdempotencyKey("e6", outbox.KindUndoNotice)
	f, s := compCanned()
	f.status["e6"] = "undone"
	f.rows = append(f.rows, outboxRow{ID: 13, EventID: "e6", Kind: outbox.KindUndoNotice, Status: "sent", Key: undoKey, RetractsID: 1})
	s.Effects = append(s.Effects, sink.Effect{Seq: 9, Key: undoKey, EventID: "e6", Kind: outbox.KindUndoNotice})
	_, got := judgeCompensation(expectOutbox(hist), f, &s, true)
	wantViolations(t, got, "outbox_unexpected e6/undo_notice", "effect_unexpected e6/undo_notice")
	for _, v := range got {
		if !strings.Contains(v.Detail, reason) {
			t.Errorf("%s %s: detail %q does not say %q", v.Kind, v.Subject, v.Detail, reason)
		}
	}
}

// Measures on the fully compensated state, and without a sink (DB rules only:
// a missing effect cannot be judged, unmatched stays 0).
func TestJudgeCompensationMeasures(t *testing.T) {
	f, s := compCanned()
	m, v := judgeCompensation(expectOutbox(cannedHistory()), f, &s, true)
	wantViolations(t, v)
	if want := (CompensationMeasures{Compensations: 2, Cancellations: 1}); m != want {
		t.Errorf("measures %+v, want %+v", m, want)
	}
	dropEffect(&s, "e1", outbox.KindUndoNotice)
	m, v = judgeCompensation(expectOutbox(cannedHistory()), f, nil, false)
	wantViolations(t, v)
	if want := (CompensationMeasures{Compensations: 2, Cancellations: 1}); m != want {
		t.Errorf("measures without sink %+v, want %+v", m, want)
	}
	if ix := indexCompensation(f); len(ix.want) != 2 {
		t.Errorf("expected retractions %v, want e1 and e2 only (none for the cancelled e3)", ix.want)
	}
}

// Model rule (D6): the forward check keeps expecting the welcome/receipt
// effect; only a cancelled original of an UNDONE event exempts it.
func TestJudgeEffectsCancelledOriginal(t *testing.T) {
	f := cannedFacts()
	s := cannedSnap(f)
	dropEffect(&s, "e1", outbox.KindWelcomeEmail)
	rowOf(&f, "e1").Status = outbox.StatusCancelled
	f.status["e1"] = "undone"
	wantViolations(t, judgeEffects(expectOutbox(cannedHistory()), f, s))
	f.status["e1"] = "done"
	wantViolations(t, judgeEffects(expectOutbox(cannedHistory()), f, s), "effect_missing e1/welcome_email")
}

// The compensation judge reads possibly corrupt state too.
func TestJudgeCompensationNoPanicOnCorruptState(t *testing.T) {
	rows := []outboxRow{{ID: 1, Kind: outbox.KindUndoNotice, RetractsID: 1}, {ID: 2, Status: outbox.StatusCancelled}, {}}
	judgeCompensation(outboxExpectation{}, outboxFacts{rows: rows}, &sink.Snapshot{Effects: []sink.Effect{{}}, Conflicts: []sink.Conflict{{}}}, true)
	judgeCompensation(expectOutbox(nil), outboxFacts{}, nil, true)
	_, got := judgeCompensation(expectOutbox(cannedHistory()), outboxFacts{rows: rows}, nil, true)
	if len(got) == 0 {
		t.Error("corrupt compensation rows gave no violations")
	}
}

// Offset 0 keeps the worker's FAULT_SEEDs as before phase 9; the relay's
// start far above them.
func TestFaultSeed(t *testing.T) {
	if got := faultSeed(3, 0, 7); got != 300007 {
		t.Errorf("worker FAULT_SEED %d, want 300007", got)
	}
	if got := faultSeed(3, RelaySeedOffset, 1); got != 350001 {
		t.Errorf("relay FAULT_SEED %d, want 350001", got)
	}
}
