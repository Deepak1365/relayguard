package sim

import (
	"strings"
	"testing"

	"github.com/Deepak1365/relayguard/internal/outbox"
	"github.com/Deepak1365/relayguard/internal/sink"
)

// naiveSnap is a clean naive sink: no keys, one effect per message the naive
// receiver would send for cannedHistory. It has no stale concept, so it also
// sends a notice for e4 (which RelayGuard would skip as stale).
func naiveSnap() sink.Snapshot {
	var s sink.Snapshot
	for i, m := range []struct{ ev, kind string }{
		{"e1", outbox.KindWelcomeEmail}, {"e2", outbox.KindReceiptEmail},
		{"e3", outbox.KindSubscriptionNotice}, {"e4", outbox.KindSubscriptionNotice},
		{"e5", outbox.KindSubscriptionNotice},
	} {
		s.Effects = append(s.Effects, sink.Effect{Seq: i + 1, EventID: m.ev, Kind: m.kind, Body: []byte("{}")})
		s.Deliveries = append(s.Deliveries, sink.Delivery{Seq: i + 1, EventID: m.ev, Kind: m.kind})
	}
	return s
}

func addNaiveEffect(s *sink.Snapshot, ev, kind string) {
	n := len(s.Effects) + 1
	s.Effects = append(s.Effects, sink.Effect{Seq: n, EventID: ev, Kind: kind})
	s.Deliveries = append(s.Deliveries, sink.Delivery{Seq: n, EventID: ev, Kind: kind})
}

// One control per naive rule, plus the positive control (clean) and the rules
// that must NOT fire for naive. Each case differs from clean in one input.
func TestJudgeNaiveEffects(t *testing.T) {
	cases := []struct {
		name   string
		damage func(s *sink.Snapshot)
		want   []string
		detail string
	}{
		{"clean, incl. a notice for the event RelayGuard calls stale", func(s *sink.Snapshot) {}, nil, ""},
		{"keyless duplicate welcome", func(s *sink.Snapshot) { addNaiveEffect(s, "e1", outbox.KindWelcomeEmail) },
			[]string{"effect_duplicate e1/welcome_email"}, "2 distinct effects (keys none, none)"},
		{"duplicate receipt", func(s *sink.Snapshot) { addNaiveEffect(s, "e2", outbox.KindReceiptEmail) },
			[]string{"effect_duplicate e2/receipt_email"}, "2 distinct effects"},
		{"duplicate notice", func(s *sink.Snapshot) { addNaiveEffect(s, "e3", outbox.KindSubscriptionNotice) },
			[]string{"effect_duplicate e3/subscription_notice"}, "2 distinct effects"},
		{"missing welcome", func(s *sink.Snapshot) { s.Effects = s.Effects[1:] },
			[]string{"effect_missing e1/welcome_email"}, "no effect at the sink"},
		{"unexpected: event not in history", func(s *sink.Snapshot) { addNaiveEffect(s, "e99", outbox.KindWelcomeEmail) },
			[]string{"effect_unexpected e99/welcome_email"}, "not in the generated history"},
		{"unexpected: wrong kind for the event", func(s *sink.Snapshot) { addNaiveEffect(s, "e2", outbox.KindWelcomeEmail) },
			[]string{"effect_unexpected e2/welcome_email"}, "kind welcome_email"},
		{"unexpected: unattributed", func(s *sink.Snapshot) {
			s.Effects = append(s.Effects, sink.Effect{Seq: 9})
		}, []string{"effect_unexpected sink-effect-9"}, "cannot be attributed"},
		{"unexpected: notice for unknown event", func(s *sink.Snapshot) { addNaiveEffect(s, "e99", outbox.KindSubscriptionNotice) },
			[]string{"effect_unexpected e99/subscription_notice"}, "not in the generated history"},
		{"unexpected: notice for a customer.created event", func(s *sink.Snapshot) { addNaiveEffect(s, "e1", outbox.KindSubscriptionNotice) },
			[]string{"effect_unexpected e1/subscription_notice"}, "kind subscription_notice"},

		// Rules RelayGuard has and naive must not: a missing notice (naive may
		// have lost the event, and has no stale concept) and conflicts (no
		// key, so nothing to conflict on) are silent.
		{"missing notice is not judged", func(s *sink.Snapshot) { s.Effects = s.Effects[:4] }, nil, ""},
		{"conflicts are not judged", func(s *sink.Snapshot) {
			s.Conflicts = append(s.Conflicts, sink.Conflict{Seq: 9, Key: "k"})
		}, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := naiveSnap()
			c.damage(&s)
			got := judgeNaiveEffects(expectOutbox(cannedHistory()), s)
			wantViolations(t, got, c.want...)
			if c.detail != "" && !strings.Contains(got[0].Detail, c.detail) {
				t.Errorf("detail %q, want it to contain %q", got[0].Detail, c.detail)
			}
		})
	}
}

// The measures of a naive run: no outbox rows, nothing absorbed (keyless
// deliveries are each their own effect), raw deliveries counted.
func TestCheckNaiveEffectsMeasures(t *testing.T) {
	s := naiveSnap()
	addNaiveEffect(&s, "e1", outbox.KindWelcomeEmail)
	m, v := CheckNaiveEffects(cannedHistory(), s)
	if m.Rows != 0 || m.Absorbed != 0 || m.RawDeliveries != 6 || m.Effects != 6 {
		t.Errorf("measures %+v, want rows 0, absorbed 0, raw 6, effects 6", m)
	}
	wantViolations(t, v, "effect_duplicate e1/welcome_email")
}
