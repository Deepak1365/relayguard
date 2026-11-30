// Package outbox records side effects (emails, API calls) as rows written in
// the same transaction as the event's effect. If that transaction commits, the
// message exists and a relay will deliver it at least once; if it rolls back,
// the apply fails or crashes, the message never existed. That removes the
// "sent but not committed" and "committed but not sent" windows of sending
// inline.
//
// Outbox rows are append-only facts, not undoable state: they are not in
// change_log, and an email cannot be unsent. Undo therefore never deletes or
// edits a sent row. It may only (a) mark a never-claimed original 'cancelled'
// (nothing was sent, migration 00008 makes the database refuse otherwise) or
// (b) enqueue an 'undo_notice' that retracts a delivered or dead original
// (EnqueueRetraction). Both are decided by undo (docs/undo-compensation-plan.md).
package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Kinds, as stored in outbox.kind (CHECK in migrations 00007 and 00008).
const (
	KindWelcomeEmail       = "welcome_email"
	KindReceiptEmail       = "receipt_email"
	KindSubscriptionNotice = "subscription_notice"
	// KindUndoNotice retracts an earlier message of the same inbox row.
	KindUndoNotice       = "undo_notice"
	idempotencyKeyPrefix = "rg:stripe:"
)

// Statuses used by code outside the relay (outbox.status, migration 00008).
// StatusCancelled: the row was never claimed and undo withdrew it.
const StatusCancelled = "cancelled"

// HeaderIdempotencyKey is the HTTP header that carries IdempotencyKey to the
// consumer (the name Stripe and others use). The relay sets it and the test
// consumer (internal/sink) reads it, both from this one constant.
const HeaderIdempotencyKey = "Idempotency-Key"

// Row is the part of an existing outbox row that EnqueueRetraction needs.
// Payload is the stored JSON of the original message.
type Row struct {
	ID             int64
	InboxID        int64
	Generation     int
	Kind           string
	IdempotencyKey string
	Payload        []byte
}

// Message is one enqueued side effect, as stored. The relay (cmd/relay) reads
// each claimed row into it; Payload is the stored JSON text, sent as is.
type Message struct {
	InboxID        int64
	Generation     int
	Kind           string
	IdempotencyKey string
	Payload        []byte
}

// IdempotencyKey is the stable key a consumer dedupes on. It is the business
// identity of the effect (event + kind), not the outbox row id: ids restart
// after a data reset, and a real provider would answer a new message with the
// stored response of an old key. No generation: an inbox row has at most one
// committed apply, so (event, kind) is already unique.
func IdempotencyKey(eventID, kind string) string {
	return idempotencyKeyPrefix + eventID + ":" + kind
}

// ParseIdempotencyKey is the inverse of IdempotencyKey: it returns the event
// id and kind a key was built from, or ok=false if key does not have that
// shape. The test consumer (internal/sink) uses it to attribute deliveries to
// (event, kind); keeping both directions here means the format cannot drift.
// Stripe event ids contain no ':', so the first ':' after the prefix ends the
// event id; the kind must be one of the known kinds.
func ParseIdempotencyKey(key string) (eventID, kind string, ok bool) {
	rest, found := strings.CutPrefix(key, idempotencyKeyPrefix)
	if !found {
		return "", "", false
	}
	eventID, kind, found = strings.Cut(rest, ":")
	if !found || eventID == "" {
		return "", "", false
	}
	switch kind {
	case KindWelcomeEmail, KindReceiptEmail, KindSubscriptionNotice, KindUndoNotice:
		return eventID, kind, true
	}
	return "", "", false
}

// Writer enqueues the messages of ONE apply of one inbox event. Like the
// changelog Recorder, create a fresh one per attempt.
type Writer struct {
	inboxID    int64
	generation int
	n          int
}

// NewWriter returns a Writer for inbox row inboxID, applied at generation
// (the row's replay_count, the same value the change recorder uses).
func NewWriter(inboxID int64, generation int) *Writer {
	return &Writer{inboxID: inboxID, generation: generation}
}

// Len is how many messages this Writer has enqueued.
func (w *Writer) Len() int { return w.n }

// Enqueue inserts a pending message through tx, which must be the apply's own
// transaction or savepoint (never the pool: a message written outside it would
// survive a rollback of the effect). payload is copied, stamped with
// "event_id" and "kind" (so a consumer, even one that ignores the key, can
// attribute the message; the caller must not set them), and marshalled to JSON
// now, so every later delivery attempt sends identical bytes.
func (w *Writer) Enqueue(ctx context.Context, tx pgx.Tx, kind, eventID string, payload map[string]any) error {
	if kind == KindUndoNotice {
		return errors.New("outbox: undo_notice must be enqueued with EnqueueRetraction")
	}
	return w.enqueue(ctx, tx, kind, eventID, w.generation, nil, payload)
}

// EnqueueRetraction inserts an undo_notice that retracts original, an existing
// row of the same inbox row and event. The payload is {to, retracts_key,
// retracts_kind} (plus the stamped event_id and kind): the original's
// recipient, and which message to disregard. The operator's reason and the
// restored state are deliberately left out (the reason would leak to the
// customer). generation is the original's, the apply generation being
// retracted. The key is the plain IdempotencyKey(eventID, undo_notice): an
// inbox row has at most one undo, and outbox_once enforces it.
func (w *Writer) EnqueueRetraction(ctx context.Context, tx pgx.Tx, eventID string, original Row) error {
	if w == nil {
		return errors.New("outbox: nil writer")
	}
	if original.InboxID != w.inboxID {
		return fmt.Errorf("outbox: retraction of row %d belongs to inbox %d, writer is for inbox %d",
			original.ID, original.InboxID, w.inboxID)
	}
	if original.ID == 0 || original.Kind == KindUndoNotice || original.IdempotencyKey == "" {
		return fmt.Errorf("outbox: cannot retract row %d (kind %q, key %q)", original.ID, original.Kind, original.IdempotencyKey)
	}
	// The retraction's own key and attribution name eventID, and its payload
	// names the original's key: they must be the same event.
	if ev, _, ok := ParseIdempotencyKey(original.IdempotencyKey); !ok || ev != eventID {
		return fmt.Errorf("outbox: row %d key %q is not for event %q", original.ID, original.IdempotencyKey, eventID)
	}
	var orig struct {
		To any `json:"to"`
	}
	if err := json.Unmarshal(original.Payload, &orig); err != nil {
		return fmt.Errorf("outbox: decode payload of row %d: %w", original.ID, err)
	}
	return w.enqueue(ctx, tx, KindUndoNotice, eventID, original.Generation, &original.ID, map[string]any{
		"to":            orig.To,
		"retracts_key":  original.IdempotencyKey,
		"retracts_kind": original.Kind,
	})
}

// enqueue is the one INSERT behind Enqueue and EnqueueRetraction.
func (w *Writer) enqueue(ctx context.Context, tx pgx.Tx, kind, eventID string, generation int, retractsID *int64, payload map[string]any) error {
	if w == nil {
		return errors.New("outbox: nil writer")
	}
	if eventID == "" {
		return errors.New("outbox: empty event id")
	}
	stamped := make(map[string]any, len(payload)+2)
	for k, v := range payload {
		stamped[k] = v
	}
	for _, reserved := range []string{"event_id", "kind"} {
		if _, set := payload[reserved]; set {
			return fmt.Errorf("outbox: payload sets reserved key %q", reserved)
		}
	}
	stamped["event_id"] = eventID
	stamped["kind"] = kind
	body, err := json.Marshal(stamped)
	if err != nil {
		return fmt.Errorf("outbox: marshal %s payload: %w", kind, err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO outbox (inbox_id, generation, kind, idempotency_key, payload, retracts_id)
		VALUES ($1, $2, $3, $4, $5::text::jsonb, $6)`,
		w.inboxID, generation, kind, IdempotencyKey(eventID, kind), string(body), retractsID); err != nil {
		return fmt.Errorf("enqueue %s for inbox %d: %w", kind, w.inboxID, err)
	}
	w.n++
	return nil
}
