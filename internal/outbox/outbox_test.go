package outbox

import (
	"context"
	"strings"
	"testing"
)

func TestEnqueueRejectsReservedPayloadKeys(t *testing.T) {
	w := NewWriter(1, 0)
	for _, key := range []string{"event_id", "kind"} {
		// A nil tx is fine: the check must fire before the database is touched.
		err := w.Enqueue(context.Background(), nil, KindWelcomeEmail, "evt_1", map[string]any{key: "x"})
		if err == nil || !strings.Contains(err.Error(), "reserved key") {
			t.Errorf("payload with %q: err=%v, want a reserved-key error", key, err)
		}
	}
	if w.Len() != 0 {
		t.Fatalf("Len = %d after rejected enqueues, want 0", w.Len())
	}
}

func TestParseIdempotencyKeyRoundTrip(t *testing.T) {
	for _, kind := range []string{KindWelcomeEmail, KindReceiptEmail, KindSubscriptionNotice, KindUndoNotice} {
		key := IdempotencyKey("evt_123", kind)
		ev, k, ok := ParseIdempotencyKey(key)
		if !ok || ev != "evt_123" || k != kind {
			t.Fatalf("ParseIdempotencyKey(%q) = %q, %q, %v; want evt_123, %s, true", key, ev, k, ok, kind)
		}
	}
}

func TestParseIdempotencyKeyRejectsOtherShapes(t *testing.T) {
	for _, key := range []string{
		"",
		"evt_1:welcome_email",             // no prefix
		"rg:stripe:",                      // nothing after the prefix
		"rg:stripe:evt_1",                 // no kind
		"rg:stripe::welcome_email",        // empty event id
		"rg:stripe:evt_1:unknown_kind",    // kind not in the CHECK list
		"rg:stripe:evt_1:welcome_email:x", // trailing part: kind is "welcome_email:x"
		"0b6f3c1e-5c43-4c8e-9b39-7f1e2d9a0c11",
	} {
		if ev, k, ok := ParseIdempotencyKey(key); ok {
			t.Errorf("ParseIdempotencyKey(%q) = %q, %q, true; want ok=false", key, ev, k)
		}
	}
}
