package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Deepak1365/relayguard/internal/db"
	"github.com/Deepak1365/relayguard/internal/dbtest"
	"github.com/Deepak1365/relayguard/internal/fault"
)

// post runs one webhook through the real handler, like the provider would.
func post(t *testing.T, s *server, id, typ string, object map[string]any) int {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"id": id, "type": typ, "created": dbtest.DefaultCreated,
		"data": map[string]any{"object": object},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	s.handleWebhook(rec, req)
	return rec.Code
}

func insertCustomer(t *testing.T, pool *pgxpool.Pool, stripeID, email string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO customers (stripe_customer_id, email) VALUES ($1, $2)`, stripeID, email); err != nil {
		t.Fatal(err)
	}
}

// Every event the baseline applies sends exactly one keyless message with the
// event's identity and the kind's payload fields; events it does not apply
// (unknown customer, unhandled type) send nothing; a redelivered event is
// applied again and so sent again (the flaw the harness measures).
func TestDBNaiveSendsPerAppliedEvent(t *testing.T) {
	pool := dbtest.Pool(t)
	srv, got := recordingSink(t, http.StatusOK, 0)
	s := &server{pool: pool, sinkURL: srv.URL}

	cus := "cus_dbtest_n1"
	steps := []struct {
		id, typ string
		obj     map[string]any
		code    int // 0 means 200
	}{
		{"evt_dbtest_n1", "customer.created", map[string]any{"id": cus, "email": "n1@example.com"}, 0},
		{"evt_dbtest_n2", "invoice.paid", dbtest.InvoiceObject("in_n2", cus, 2500), 0},
		{"evt_dbtest_n3", "customer.subscription.created", dbtest.SubscriptionObject("sub_n3", cus, "active"), 0},
		{"evt_dbtest_n4", "invoice.paid", dbtest.InvoiceObject("in_n4", "cus_dbtest_unknown", 100), 0},            // ignored: no customer
		{"evt_dbtest_n5", "charge.refunded", map[string]any{"id": "ch_n5"}, 0},                                    // skipped: unhandled
		{"evt_dbtest_n3", "customer.subscription.created", dbtest.SubscriptionObject("sub_n3", cus, "active"), 0}, // redelivery
		// A redelivered customer.created fails on the unique key: 500, and a
		// failed apply must not send (notify only runs after a successful one).
		{"evt_dbtest_n1", "customer.created", map[string]any{"id": cus, "email": "n1@example.com"}, http.StatusInternalServerError},
	}
	for i, st := range steps {
		want := st.code
		if want == 0 {
			want = http.StatusOK
		}
		before := len(got())
		if code := post(t, s, st.id, st.typ, st.obj); code != want {
			t.Fatalf("%s %s: status %d, want %d", st.id, st.typ, code, want)
		}
		if want != http.StatusOK && len(got()) != before {
			t.Fatalf("step %d (%s %s): status %d but the sink saw %d new request(s), want none", i+1, st.id, st.typ, want, len(got())-before)
		}
	}

	reqs := got()
	want := []struct {
		event, kind string
		fields      map[string]any
	}{
		{"evt_dbtest_n1", "welcome_email", map[string]any{"to": "n1@example.com", "customer_id": cus}},
		{"evt_dbtest_n2", "receipt_email", map[string]any{"to": "n1@example.com", "invoice_id": "in_n2", "credits": float64(25)}},
		{"evt_dbtest_n3", "subscription_notice", map[string]any{"to": "n1@example.com", "subscription_id": "sub_n3", "status": "active"}},
		{"evt_dbtest_n3", "subscription_notice", map[string]any{"to": "n1@example.com", "subscription_id": "sub_n3", "status": "active"}},
	}
	if len(reqs) != len(want) {
		t.Fatalf("sink saw %d requests, want %d", len(reqs), len(want))
	}
	for i, w := range want {
		r := reqs[i]
		if _, ok := r.header["Idempotency-Key"]; ok {
			t.Errorf("request %d carries an Idempotency-Key", i+1)
		}
		if r.body["event_id"] != w.event || r.body["kind"] != w.kind {
			t.Errorf("request %d: event/kind %v/%v, want %s/%s", i+1, r.body["event_id"], r.body["kind"], w.event, w.kind)
		}
		for k, v := range w.fields {
			if r.body[k] != v {
				t.Errorf("request %d: body[%q] = %v, want %v", i+1, k, r.body[k], v)
			}
		}
		if len(r.body) != len(w.fields)+2 {
			t.Errorf("request %d: body %s has unexpected keys", i+1, r.rawBody)
		}
	}
}

// A failing, hung or absent sink never changes the answer to the provider: the
// baseline logs and acknowledges anyway, and its writes stay.
func TestDBNaiveSinkFailureStill200(t *testing.T) {
	pool := dbtest.Pool(t)
	fail, _ := recordingSink(t, http.StatusInternalServerError, 0)
	slow, _ := recordingSink(t, http.StatusOK, 400*time.Millisecond)
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	withClient(t, &http.Client{Timeout: 50 * time.Millisecond})

	i := 0
	for name, url := range map[string]string{"500": fail.URL, "hang": slow.URL, "down": deadURL} {
		i++
		s := &server{pool: pool, sinkURL: url}
		cus := "cus_dbtest_f_" + name
		if code := post(t, s, "evt_dbtest_f_"+name, "customer.created", map[string]any{"id": cus, "email": "f@example.com"}); code != http.StatusOK {
			t.Errorf("sink %s: status %d, want 200", name, code)
		}
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM customers WHERE stripe_customer_id = $1`, cus).Scan(&n); err != nil || n != 1 {
			t.Errorf("sink %s: customer rows %d (err %v), want 1", name, n, err)
		}
	}
}

// naiveCrashChildVar makes TestDBNaiveCrashBeforeResponseSendsTwice act as the
// naive process instead of the test.
const naiveCrashChildVar = "RELAYGUARD_NAIVE_SINK_CRASH_CHILD"

// The point of the exception to Rule 4: the send happens BEFORE the
// before_response fault point. A crash there loses the 200, the provider
// resends, and the consumer has received the message twice, both without a key.
func TestDBNaiveCrashBeforeResponseSendsTwice(t *testing.T) {
	cus := "cus_dbtest_crash"
	obj := dbtest.InvoiceObject("in_crash", cus, 1000)
	if os.Getenv(naiveCrashChildVar) == "1" {
		pool, err := db.Connect(context.Background(), os.Getenv("DATABASE_URL"))
		if err != nil {
			t.Fatalf("child connect: %v", err)
		}
		s := &server{pool: pool, faults: fault.Always("before_response"), sinkURL: os.Getenv("SINK_URL")}
		code := post(t, s, "evt_dbtest_crash", "invoice.paid", obj)
		t.Fatalf("child survived the before_response fault: status %d", code)
	}
	pool := dbtest.Pool(t)
	insertCustomer(t, pool, cus, "c@example.com")
	srv, got := recordingSink(t, http.StatusOK, 0)

	cmd := exec.Command(os.Args[0], "-test.run=^TestDBNaiveCrashBeforeResponseSendsTwice$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), naiveCrashChildVar+"=1", "SINK_URL="+srv.URL)
	out, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("child: err=%v, want a non-zero exit; output:\n%s", err, out)
	}
	if !strings.Contains(string(out), "FAULT: crashing at before_response") {
		t.Fatalf("child exited (%v) without the injected crash; output:\n%s", err, out)
	}
	if n := len(got()); n != 1 {
		t.Fatalf("sink saw %d requests before the crash, want 1 (the send must precede the fault point)", n)
	}

	// The provider resends the event it never got a 200 for.
	s := &server{pool: pool, sinkURL: srv.URL}
	if code := post(t, s, "evt_dbtest_crash", "invoice.paid", obj); code != http.StatusOK {
		t.Fatalf("resend: status %d, want 200", code)
	}
	reqs := got()
	if len(reqs) != 2 {
		t.Fatalf("sink saw %d requests after the resend, want 2", len(reqs))
	}
	for i, r := range reqs {
		if _, ok := r.header["Idempotency-Key"]; ok {
			t.Errorf("request %d carries an Idempotency-Key", i+1)
		}
		if r.body["event_id"] != "evt_dbtest_crash" || r.body["kind"] != "receipt_email" {
			t.Errorf("request %d: event/kind %v/%v", i+1, r.body["event_id"], r.body["kind"])
		}
	}
}
