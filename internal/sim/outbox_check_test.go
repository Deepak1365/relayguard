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

func TestCompareOutboxSnapshots(t *testing.T) {
	base := OutboxSnapshot{Rows: []string{"r1", "r2"}, Effects: []string{"x"}, HasEffects: true}
	same := OutboxSnapshot{Rows: []string{"r1", "r2"}, Effects: []string{"x"}, HasEffects: true}
	wantViolations(t, CompareOutboxSnapshots(base, same))

	row := same
	row.Rows = []string{"r1", "r2 changed"}
	wantViolations(t, CompareOutboxSnapshots(base, row), "undo_outbox_changed outbox")

	gone := same
	gone.Rows = []string{"r1"}
	wantViolations(t, CompareOutboxSnapshots(base, gone), "undo_outbox_changed outbox")

	eff := same
	eff.Effects = []string{"x", "y"}
	wantViolations(t, CompareOutboxSnapshots(base, eff), "undo_outbox_changed sink")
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
