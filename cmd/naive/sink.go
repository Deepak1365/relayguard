package main

// The ONE addition to the baseline (phase 9, user-approved exception to Rule 4,
// docs/phase9-plan.md "Naive"): a side-effect send in the tutorial style.
//
// Active only when SINK_URL is set. After the handler's writes, each applied
// event POSTs its message (email or notice) to the sink with NO idempotency key
// and no record that it was sent. The send sits before the before_response
// fault point, so a crash there makes the provider resend the event and the
// consumer gets a second message. Send errors are logged and ignored: the
// handler still answers 200, as tutorials do.
//
// The body carries the same keys the sink attributes by (event_id, kind) and
// the same payload fields RelayGuard's outbox stores for that kind, so effects
// are attributed to events the same way for both targets. This file stays
// self-contained on purpose: the baseline must not share code with the
// system it is measured against.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/Deepak1365/relayguard/internal/stripeevent"
)

// sinkClient's timeout keeps a dead or hung sink from holding the handler. A
// variable so tests can shorten it.
var sinkClient = &http.Client{Timeout: 2 * time.Second}

// notify sends the message for an applied event, if SINK_URL is set. With it
// unset nothing is touched: no client call, no database read.
func (s *server) notify(ctx context.Context, evt stripeevent.Event) {
	if s.sinkURL == "" {
		return
	}
	kind, payload, err := s.message(ctx, evt)
	if err != nil {
		log.Printf("sink: no message for %s: %v", evt.ID, err)
		return
	}
	if kind == "" {
		return
	}
	payload["event_id"] = evt.ID
	payload["kind"] = kind
	body, err := json.Marshal(payload)
	if err != nil {
		log.Printf("sink: encode %s: %v", evt.ID, err)
		return
	}
	// No Idempotency-Key header (deliberate flaw).
	resp, err := sinkClient.Post(s.sinkURL, "application/json", bytes.NewReader(body))
	if err != nil {
		log.Printf("sink: send %s (%s) failed: %v", evt.ID, kind, err)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		log.Printf("sink: send %s (%s) got status %d", evt.ID, kind, resp.StatusCode)
	}
}

// message builds the kind and payload for an event type. Naive has no stale
// concept, so a subscription event always sends. kind "" means no message.
func (s *server) message(ctx context.Context, evt stripeevent.Event) (string, map[string]any, error) {
	switch evt.Type {
	case "customer.created":
		var c stripeevent.Customer
		if err := json.Unmarshal(evt.Data.Object, &c); err != nil {
			return "", nil, fmt.Errorf("decode customer: %w", err)
		}
		return "welcome_email", map[string]any{"to": c.Email, "customer_id": c.ID}, nil

	case "invoice.paid":
		var inv stripeevent.Invoice
		if err := json.Unmarshal(evt.Data.Object, &inv); err != nil {
			return "", nil, fmt.Errorf("decode invoice: %w", err)
		}
		email, err := s.customerEmail(ctx, inv.Customer)
		if err != nil {
			return "", nil, err
		}
		return "receipt_email", map[string]any{
			"to": email, "invoice_id": inv.ID, "credits": inv.AmountPaid / 100}, nil

	case "customer.subscription.created",
		"customer.subscription.updated",
		"customer.subscription.deleted":
		var sub stripeevent.Subscription
		if err := json.Unmarshal(evt.Data.Object, &sub); err != nil {
			return "", nil, fmt.Errorf("decode subscription: %w", err)
		}
		email, err := s.customerEmail(ctx, sub.Customer)
		if err != nil {
			return "", nil, err
		}
		return "subscription_notice", map[string]any{
			"to": email, "subscription_id": sub.ID, "status": sub.Status}, nil
	}
	return "", nil, nil
}

// customerEmail reads the stored email (nil if NULL), like the outbox payloads.
func (s *server) customerEmail(ctx context.Context, stripeID string) (*string, error) {
	var email *string
	if err := s.pool.QueryRow(ctx,
		`SELECT email FROM customers WHERE stripe_customer_id = $1`, stripeID).Scan(&email); err != nil {
		return nil, fmt.Errorf("read email of %s: %w", stripeID, err)
	}
	return email, nil
}
