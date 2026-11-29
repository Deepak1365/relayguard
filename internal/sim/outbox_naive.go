package sim

import (
	"fmt"
	"strings"

	"github.com/Deepak1365/relayguard/internal/sink"
)

// CheckNaiveEffects judges the sink's effects for -target naive -outbox (phase
// 9 step 9d). It needs no database: the naive receiver writes no inbox and no
// outbox, so there are no DB-side outbox_* rules for it and no inbox status
// to consult. The sink is the only witness.
//
// Rules, weaker than RelayGuard's on purpose (docs/phase9-plan.md "Checker"
// and the "9d implementation note", which adds the notice unexpected rule):
//
//   - welcome_email / receipt_email: the model says exactly one message per
//     customer.created / invoice.paid event, so effect_missing (a lost or
//     crashed event never sent), effect_duplicate (a resend sent again) and
//     effect_unexpected (an event not in the history, or the wrong kind for
//     its event type) apply as for RelayGuard.
//   - subscription_notice: effect_duplicate and effect_unexpected (history and
//     kind, the same test as for the emails), but never effect_missing. Whether
//     a notice is expected depends on delivery order and on whether the write
//     happened, and the naive receiver has no stale concept and no status to
//     judge it by.
//   - effect_conflict never applies: the naive sender sends no idempotency
//     key, and a conflict is a key reused with another body.
//   - effect_key_mismatch never applies either: it needs a key.
//
// Measures: Rows is 0 (no outbox), Absorbed is 0 (keyless deliveries are never
// absorbed), so raw_deliveries == effects.
func CheckNaiveEffects(events []Event, snap sink.Snapshot) (OutboxMeasures, []Violation) {
	return measure(outboxFacts{}, &snap), judgeNaiveEffects(expectOutbox(events), snap)
}

func judgeNaiveEffects(exp outboxExpectation, snap sink.Snapshot) []Violation {
	var v []Violation
	groups := map[outboxFact][]sink.Effect{}
	var order []outboxFact
	for _, e := range snap.Effects {
		if e.EventID == "" || e.Kind == "" {
			v = append(v, Violation{KindEffectUnexpected, fmt.Sprintf("sink-effect-%d", e.Seq),
				"effect cannot be attributed to an event and kind"})
			continue
		}
		f := outboxFact{e.EventID, e.Kind}
		if _, seen := groups[f]; !seen {
			order = append(order, f)
		}
		groups[f] = append(groups[f], e)
	}
	for _, f := range order {
		g := groups[f]
		if why := naiveUnexpectedReason(exp, f); why != "" {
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
	// Only model-derived messages can be missing. Notices are never expected
	// for naive (see above), so exp.expected is not used.
	want := map[outboxFact]string{}
	for f := range exp.model {
		want[f] = "from the model"
	}
	for _, f := range exp.orderedFacts(want) {
		if len(groups[f]) == 0 {
			v = append(v, Violation{KindEffectMissing, f.subject(), "no effect at the sink; expected " + want[f]})
		}
	}
	return v
}

// naiveUnexpectedReason is unexpectedReason without the inbox-status part:
// the naive receiver has no inbox, so only the history and the kind can say
// a message must not exist.
func naiveUnexpectedReason(exp outboxExpectation, f outboxFact) string {
	typ, ok := exp.types[f.EventID]
	switch {
	case !ok:
		return "event is not in the generated history"
	case messageKind(typ) != f.Kind:
		return fmt.Sprintf("kind %s, but a %s event produces %q", f.Kind, typ, messageKind(typ))
	}
	return ""
}
