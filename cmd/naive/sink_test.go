package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/Deepak1365/relayguard/internal/stripeevent"
)

// sinkRequest is what the fake sink saw.
type sinkRequest struct {
	method  string
	header  http.Header
	body    map[string]any
	rawBody []byte
}

// recordingSink answers with status and records every request.
func recordingSink(t *testing.T, status int, delay time.Duration) (*httptest.Server, func() []sinkRequest) {
	t.Helper()
	var mu sync.Mutex
	var got []sinkRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		got = append(got, sinkRequest{method: r.Method, header: r.Header.Clone(), body: body, rawBody: raw})
		mu.Unlock()
		time.Sleep(delay)
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []sinkRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]sinkRequest(nil), got...)
	}
}

// countingTransport counts every attempt to make a request, including ones
// that would fail to connect (an empty URL fails before any socket exists).
type countingTransport struct {
	mu sync.Mutex
	n  int
}

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return nil, errors.New("counting transport: no real requests")
}

func (c *countingTransport) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// withClient swaps the package client for the test and restores it after.
func withClient(t *testing.T, c *http.Client) {
	t.Helper()
	old := sinkClient
	sinkClient = c
	t.Cleanup(func() { sinkClient = old })
}

func customerEvent(id, cus string, email any) stripeevent.Event {
	var evt stripeevent.Event
	evt.ID, evt.Type = id, "customer.created"
	obj, _ := json.Marshal(map[string]any{"id": cus, "email": email})
	evt.Data.Object = obj
	return evt
}

// With SINK_URL unset the baseline must behave exactly as before phase 9: not
// even an attempt to make an HTTP request, for any event type. pool is nil on
// purpose: a database read would panic.
func TestNotifyUnsetMakesNoRequest(t *testing.T) {
	ct := &countingTransport{}
	withClient(t, &http.Client{Transport: ct})
	s := &server{} // sinkURL ""
	for _, typ := range []string{"customer.created", "invoice.paid", "customer.subscription.updated", "charge.refunded"} {
		evt := customerEvent("evt_1", "cus_1", "a@example.com")
		evt.Type = typ
		s.notify(context.Background(), evt)
		// Checked per event: without the gate the first event would hit the
		// nil pool and panic, hiding this assertion.
		if n := ct.count(); n != 0 {
			t.Fatalf("%s: %d request attempts with SINK_URL unset, want 0", typ, n)
		}
	}
}

func TestNotifySendsOnceWithoutKey(t *testing.T) {
	srv, got := recordingSink(t, http.StatusOK, 0)
	s := &server{sinkURL: srv.URL}
	s.notify(context.Background(), customerEvent("evt_c1", "cus_1", "a@example.com"))

	reqs := got()
	if len(reqs) != 1 {
		t.Fatalf("sink saw %d requests, want exactly 1", len(reqs))
	}
	r := reqs[0]
	if r.method != http.MethodPost {
		t.Errorf("method %s, want POST", r.method)
	}
	// The header map is canonicalised, so this one lookup covers every
	// spelling: no idempotency key travels (the deliberate flaw).
	if v, ok := r.header["Idempotency-Key"]; ok {
		t.Errorf("Idempotency-Key header present: %v", v)
	}
	want := map[string]any{"event_id": "evt_c1", "kind": "welcome_email", "to": "a@example.com", "customer_id": "cus_1"}
	if len(r.body) != len(want) {
		t.Errorf("body %s has %d keys, want %d", r.rawBody, len(r.body), len(want))
	}
	for k, v := range want {
		if r.body[k] != v {
			t.Errorf("body[%q] = %v, want %v (body %s)", k, r.body[k], v, r.rawBody)
		}
	}
}

// A customer without an email is sent as "to": null, like the outbox payload.
func TestNotifyNullEmail(t *testing.T) {
	srv, got := recordingSink(t, http.StatusOK, 0)
	s := &server{sinkURL: srv.URL}
	s.notify(context.Background(), customerEvent("evt_c2", "cus_2", nil))
	reqs := got()
	if len(reqs) != 1 {
		t.Fatalf("sink saw %d requests, want 1", len(reqs))
	}
	if v, ok := reqs[0].body["to"]; !ok || v != nil {
		t.Errorf("body to = %v (present %v), want null; body %s", v, ok, reqs[0].rawBody)
	}
}

func TestNotifyNoMessageForUnhandledType(t *testing.T) {
	srv, got := recordingSink(t, http.StatusOK, 0)
	s := &server{sinkURL: srv.URL}
	evt := customerEvent("evt_x", "cus_x", "x@example.com")
	evt.Type = "charge.refunded"
	s.notify(context.Background(), evt)
	if n := len(got()); n != 0 {
		t.Fatalf("sink saw %d requests for an unhandled type, want 0", n)
	}
}

// A sink that fails, is down or hangs must not break the handler's flow:
// notify returns (the handler then still answers 200). A timeout test for the
// whole handler is in handler_db_test.go.
func TestNotifySinkFailuresReturn(t *testing.T) {
	slow, _ := recordingSink(t, http.StatusOK, 300*time.Millisecond)
	fail, failGot := recordingSink(t, http.StatusServiceUnavailable, 0)
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()

	withClient(t, &http.Client{Timeout: 50 * time.Millisecond})
	for name, url := range map[string]string{"503": fail.URL, "down": deadURL, "hang": slow.URL} {
		start := time.Now()
		(&server{sinkURL: url}).notify(context.Background(), customerEvent("evt_f_"+name, "cus_f", "f@example.com"))
		if d := time.Since(start); d > 250*time.Millisecond {
			t.Errorf("%s: notify took %s, the client timeout did not apply", name, d)
		}
	}
	// No retry: the error is logged and ignored (tutorial pattern).
	if n := len(failGot()); n != 1 {
		t.Errorf("failing sink saw %d requests, want 1 (no retry)", n)
	}
}
