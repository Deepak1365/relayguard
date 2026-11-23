package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Deepak1365/relayguard/internal/outbox"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func baseEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL": "postgres://example.invalid/db",
		"SINK_URL":     "http://127.0.0.1:8091/messages",
	}
}

// A lease that a send can outlast would let a second relay re-claim a message
// mid-send as a matter of course, so startup refuses it, including the
// boundary lease == timeout.
func TestRelayRefusesLeaseNotAboveTimeout(t *testing.T) {
	for _, c := range []struct {
		lease, timeout string
		ok             bool
	}{
		{"5s", "5s", false},
		{"1s", "5s", false},
		{"1s", "", false},  // default timeout 5s
		{"", "10s", false}, // default lease 10s
		{"1s", "500ms", true},
		{"", "", true}, // defaults: 10s > 5s
	} {
		env := baseEnv()
		if c.lease != "" {
			env["RELAY_LEASE"] = c.lease
		}
		if c.timeout != "" {
			env["RELAY_SEND_TIMEOUT"] = c.timeout
		}
		s, err := loadSettings(envOf(env))
		if c.ok != (err == nil) {
			t.Fatalf("lease %q timeout %q: err=%v, want ok=%v", c.lease, c.timeout, err, c.ok)
		}
		if !c.ok && !strings.Contains(err.Error(), "must be greater than RELAY_SEND_TIMEOUT") {
			t.Fatalf("lease %q timeout %q: %v, want the lease/timeout refusal", c.lease, c.timeout, err)
		}
		if c.ok && s.lease <= s.sendTimeout {
			t.Fatalf("accepted lease %s <= timeout %s", s.lease, s.sendTimeout)
		}
	}
}

func TestLoadSettingsDefaultsAndValidation(t *testing.T) {
	s, err := loadSettings(envOf(baseEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if s.lease != defaultLease || s.sendTimeout != defaultSendTimeout {
		t.Fatalf("defaults: lease %s timeout %s", s.lease, s.sendTimeout)
	}
	for name, mutate := range map[string]func(map[string]string){
		"no DATABASE_URL":   func(m map[string]string) { delete(m, "DATABASE_URL") },
		"no SINK_URL":       func(m map[string]string) { delete(m, "SINK_URL") },
		"relative SINK_URL": func(m map[string]string) { m["SINK_URL"] = "/messages" },
		"ftp SINK_URL":      func(m map[string]string) { m["SINK_URL"] = "ftp://host/x" },
		"bad lease":         func(m map[string]string) { m["RELAY_LEASE"] = "ten" },
		"zero timeout":      func(m map[string]string) { m["RELAY_SEND_TIMEOUT"] = "0s" },
		"negative lease":    func(m map[string]string) { m["RELAY_LEASE"] = "-1s" },
	} {
		env := baseEnv()
		mutate(env)
		if _, err := loadSettings(envOf(env)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		res  sendResult
		want outcome
	}{
		{sendResult{err: errors.New("timeout")}, outcomeRetry},
		{sendResult{status: 200}, outcomeSent},
		{sendResult{status: 202}, outcomeSent},
		{sendResult{status: 204}, outcomeSent},
		{sendResult{status: 500}, outcomeRetry},
		{sendResult{status: 503}, outcomeRetry},
		{sendResult{status: http.StatusConflict}, outcomeRetry},
		{sendResult{status: http.StatusTooManyRequests}, outcomeRetry},
		{sendResult{status: http.StatusRequestTimeout}, outcomeRetry},
		{sendResult{status: 400}, outcomePermanent},
		{sendResult{status: 401}, outcomePermanent},
		{sendResult{status: 404}, outcomePermanent},
		{sendResult{status: 422}, outcomePermanent},
		{sendResult{status: 302}, outcomePermanent},
	} {
		if got := classify(c.res); got != c.want {
			t.Errorf("classify(%+v) = %d, want %d", c.res, got, c.want)
		}
	}
}

// net/http would follow a 302 by re-sending the POST as a body-less GET, which
// a consumer could answer 200 without ever seeing the message. The relay must
// report the 302 itself (permanent) and never touch the redirect target.
func TestSendDoesNotFollowRedirects(t *testing.T) {
	var okHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ok", http.StatusFound)
	})
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		okHits.Add(1)
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	r := newRelay(nil, nil, settings{sinkURL: srv.URL + "/start", lease: 10 * time.Second, sendTimeout: 2 * time.Second})
	res := r.send(context.Background(), outbox.Message{IdempotencyKey: "k", Payload: []byte(`{}`)})
	if res.status != http.StatusFound || classify(res) != outcomePermanent {
		t.Fatalf("send = %+v (classified %d), want status 302 and permanent", res, classify(res))
	}
	if n := okHits.Load(); n != 0 {
		t.Fatalf("redirect target was hit %d times, want 0", n)
	}
}

func TestBackoff(t *testing.T) {
	want := []time.Duration{time.Second, time.Second, 2 * time.Second, 4 * time.Second, 32 * time.Second, maxBackoff, maxBackoff}
	for i, attempt := range []int{0, 1, 2, 3, 6, 7, 100} {
		if got := backoff(attempt); got != want[i] {
			t.Errorf("backoff(%d) = %s, want %s", attempt, got, want[i])
		}
	}
}
