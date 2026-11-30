package sink

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const testKey = "rg:stripe:evt_1:welcome_email"

// post sends one request straight to the handler (no network) and returns the
// status code.
func post(t *testing.T, s *Sink, key, body string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	if key != "" {
		req.Header.Set(HeaderIdempotencyKey, key)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec.Code
}

func TestSameKeySameBodyIsOneEffect(t *testing.T) {
	s := New(Config{})
	for i := 0; i < 3; i++ {
		if code := post(t, s, testKey, `{"to":"a@x"}`); code != http.StatusOK {
			t.Fatalf("delivery %d: status %d, want 200", i+1, code)
		}
	}
	snap := s.Snapshot()
	if len(snap.Deliveries) != 3 || len(snap.Effects) != 1 || len(snap.Conflicts) != 0 {
		t.Fatalf("deliveries=%d effects=%d conflicts=%d, want 3 1 0", len(snap.Deliveries), len(snap.Effects), len(snap.Conflicts))
	}
	want := []string{OutcomeEffect, OutcomeReplayed, OutcomeReplayed}
	for i, d := range snap.Deliveries {
		if d.Outcome != want[i] || d.Seq != i+1 || d.Key != testKey {
			t.Fatalf("delivery %d: %+v, want outcome %s seq %d", i, d, want[i], i+1)
		}
	}
	e := snap.Effects[0]
	if e.EventID != "evt_1" || e.Kind != "welcome_email" || string(e.Body) != `{"to":"a@x"}` || e.Seq != 1 {
		t.Fatalf("effect %+v, want evt_1/welcome_email from delivery 1", e)
	}
}

func TestSameKeyDifferentBodyIs422Conflict(t *testing.T) {
	s := New(Config{})
	post(t, s, testKey, `{"to":"a@x"}`)
	if code := post(t, s, testKey, `{"to":"b@x"}`); code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, want 422", code)
	}
	snap := s.Snapshot()
	if len(snap.Effects) != 1 || string(snap.Effects[0].Body) != `{"to":"a@x"}` {
		t.Fatalf("effects %+v, want only the first body", snap.Effects)
	}
	if len(snap.Conflicts) != 1 || string(snap.Conflicts[0].First) != `{"to":"a@x"}` ||
		string(snap.Conflicts[0].Got) != `{"to":"b@x"}` || snap.Conflicts[0].Seq != 2 {
		t.Fatalf("conflicts %+v", snap.Conflicts)
	}
	if snap.Deliveries[1].Outcome != OutcomeConflict {
		t.Fatalf("delivery 2 outcome %s, want conflict", snap.Deliveries[1].Outcome)
	}
}

func TestKeylessIsANewEffectEachTime(t *testing.T) {
	s := New(Config{})
	body := `{"event_id":"evt_9","kind":"receipt_email","to":"a@x"}`
	for i := 0; i < 3; i++ {
		if code := post(t, s, "", body); code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
	}
	snap := s.Snapshot()
	if len(snap.Deliveries) != 3 || len(snap.Effects) != 3 {
		t.Fatalf("deliveries=%d effects=%d, want 3 3", len(snap.Deliveries), len(snap.Effects))
	}
	for _, e := range snap.Effects {
		if e.Key != "" || e.EventID != "evt_9" || e.Kind != "receipt_email" {
			t.Fatalf("effect %+v, want keyless and attributed from the body", e)
		}
	}
}

func TestFailRateAnswers503BeforeRecording(t *testing.T) {
	s := New(Config{FailRate: 1, Seed: 1})
	if code := post(t, s, testKey, `{}`); code != http.StatusServiceUnavailable {
		t.Fatalf("status %d, want 503", code)
	}
	snap := s.Snapshot()
	if snap.InjectedFailures != 1 || len(snap.Deliveries) != 0 || len(snap.Effects) != 0 {
		t.Fatalf("%+v, want 1 injected failure and nothing recorded", snap)
	}
	// Because nothing was recorded, the resend after the 503 is a first
	// delivery (an effect), not a replay.
	s.Reset(Config{})
	post(t, s, testKey, `{}`)
	if d := s.Snapshot().Deliveries; len(d) != 1 || d[0].Outcome != OutcomeEffect {
		t.Fatalf("after reset: %+v", d)
	}
}

func TestFailRateIsSeeded(t *testing.T) {
	run := func() []int {
		s := New(Config{FailRate: 0.5, Seed: 42})
		var codes []int
		for i := 0; i < 40; i++ {
			codes = append(codes, post(t, s, "", `{}`))
		}
		return codes
	}
	a, b := run(), run()
	fails := 0
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("request %d: %d vs %d with the same seed", i, a[i], b[i])
		}
		if a[i] == http.StatusServiceUnavailable {
			fails++
		}
	}
	if fails == 0 || fails == len(a) {
		t.Fatalf("%d of %d failed at rate 0.5: the rate is not applied per request", fails, len(a))
	}
}

func TestLostAckRecordsThen500(t *testing.T) {
	s := New(Config{LostAckRate: 1, Seed: 1})
	if code := post(t, s, testKey, `{"to":"a@x"}`); code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", code)
	}
	snap := s.Snapshot()
	if len(snap.Effects) != 1 || len(snap.Deliveries) != 1 || !snap.Deliveries[0].LostAck || snap.LostAcks != 1 {
		t.Fatalf("%+v, want the effect recorded and the ack lost", snap)
	}
	// The sender's resend is absorbed: still one effect. Turn the fault off
	// without Reset (which would forget the first delivery).
	s.mu.Lock()
	s.cfg.LostAckRate = 0
	s.mu.Unlock()
	if code := post(t, s, testKey, `{"to":"a@x"}`); code != http.StatusOK {
		t.Fatalf("resend: status %d, want 200", code)
	}
	snap = s.Snapshot()
	if len(snap.Deliveries) != 2 || len(snap.Effects) != 1 || snap.Deliveries[1].Outcome != OutcomeReplayed {
		t.Fatalf("after resend: deliveries=%d effects=%d outcome=%s, want 2 1 replayed",
			len(snap.Deliveries), len(snap.Effects), snap.Deliveries[1].Outcome)
	}
}

// Many concurrent deliveries of one key must yield exactly one effect. Run
// with -race to also check the locking.
func TestConcurrentSameKeyIsOneEffect(t *testing.T) {
	s := New(Config{})
	srv := httptest.NewServer(s)
	defer srv.Close()
	const n = 50
	var wg sync.WaitGroup
	codes := make([]int, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(`{"to":"a@x"}`))
			req.Header.Set(HeaderIdempotencyKey, testKey)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Errorf("request %d: %v", i, err)
				return
			}
			resp.Body.Close()
			codes[i] = resp.StatusCode
		}(i)
	}
	wg.Wait()
	for i, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("request %d: status %d", i, c)
		}
	}
	snap := s.Snapshot()
	if len(snap.Deliveries) != n || len(snap.Effects) != 1 {
		t.Fatalf("deliveries=%d effects=%d, want %d 1", len(snap.Deliveries), len(snap.Effects), n)
	}
}

func TestSnapshotIsACopy(t *testing.T) {
	s := New(Config{})
	post(t, s, testKey, `{"to":"a@x"}`)
	snap := s.Snapshot()
	snap.Effects[0].Body[0] = 'X'
	if got := string(s.Snapshot().Effects[0].Body); got != `{"to":"a@x"}` {
		t.Fatalf("stored body changed through a snapshot: %s", got)
	}
}

func TestOnlyPost(t *testing.T) {
	s := New(Config{})
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed || len(s.Snapshot().Deliveries) != 0 {
		t.Fatalf("GET: status %d, deliveries %d", rec.Code, len(s.Snapshot().Deliveries))
	}
}

// An undo_notice (undo compensation, plan D6) is attributed like any other
// message: by the body's event_id and kind, as (event, undo_notice), not as
// the kind it retracts, which its body also names (retracts_kind). The body
// is the shape outbox.Writer.EnqueueRetraction stores. No sink code exists
// for it; this pins that none is needed.
func TestUndoNoticeIsAttributedAsUndoNotice(t *testing.T) {
	s := New(Config{})
	body := `{"to":"a@x","event_id":"evt_1","kind":"undo_notice","retracts_key":"rg:stripe:evt_1:welcome_email","retracts_kind":"welcome_email"}`
	if code := post(t, s, "rg:stripe:evt_1:undo_notice", body); code != http.StatusOK {
		t.Fatalf("status %d, want 200", code)
	}
	snap := s.Snapshot()
	if len(snap.Effects) != 1 || snap.Effects[0].EventID != "evt_1" || snap.Effects[0].Kind != "undo_notice" {
		t.Fatalf("effects %+v, want one evt_1/undo_notice", snap.Effects)
	}
	if d := snap.Deliveries[0]; d.EventID != "evt_1" || d.Kind != "undo_notice" {
		t.Fatalf("delivery %+v, want evt_1/undo_notice", d)
	}
}
