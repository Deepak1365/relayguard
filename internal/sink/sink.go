// Package sink is a SYNTHETIC test consumer for outbox messages: a fake email
// or API provider that the chaos harness and the relay tests send to. It is
// not a model of any real provider's behaviour beyond the one property under
// test, idempotency keys:
//
//   - A request with an Idempotency-Key header has an effect at most once per
//     key. The first body for a key is the effect; a later request with the
//     same key and the SAME body gets 200 again (a replay, no new effect); the
//     same key with a DIFFERENT body gets 422 and is recorded as a conflict
//     (it means the sender changed the message between retries, a bug).
//   - A request without a key has a new effect every time, like a provider
//     that does not dedupe. That is how duplicate effects become visible.
//
// Every raw delivery is recorded too, so a run can measure how many
// duplicate deliveries the keys absorbed.
//
// Faults (seeded, so a run is reproducible given the same request order):
//   - FailRate: answer 503 BEFORE recording anything (the request never
//     reached the provider's storage).
//   - LostAckRate: record the delivery and its effect, then answer 500 (the
//     effect happened but the sender cannot know: the "lost ack" case that
//     forces a resend).
//
// One mutex guards everything: the sink is a measuring instrument, so
// correctness under concurrent same-key requests matters more than throughput.
package sink

import (
	"bytes"
	"encoding/json"
	"io"
	"math/rand"
	"net/http"
	"sync"
	"time"

	"github.com/Deepak1365/relayguard/internal/outbox"
)

// HeaderIdempotencyKey is the request header the sink dedupes on.
const HeaderIdempotencyKey = outbox.HeaderIdempotencyKey

// maxBody bounds a request body. Outbox payloads are a few hundred bytes.
const maxBody = 1 << 20

// Outcomes of a recorded delivery.
const (
	OutcomeEffect   = "effect"   // first delivery of a key, or any keyless delivery: a new effect
	OutcomeReplayed = "replayed" // same key and same body as the first: absorbed, no new effect
	OutcomeConflict = "conflict" // same key, different body: 422, no new effect
)

// Config holds the seeded fault rates. The zero value means no faults.
type Config struct {
	FailRate    float64 // probability of 503 before recording
	LostAckRate float64 // probability of 500 after recording an accepted delivery
	Seed        int64
}

// Delivery is one raw request the sink recorded (503-injected requests are
// not recorded; they are only counted in Snapshot.InjectedFailures).
type Delivery struct {
	Seq     int    // 1-based order of arrival among recorded deliveries
	Key     string // "" when the request had no Idempotency-Key
	Body    []byte
	At      time.Time
	Outcome string // OutcomeEffect, OutcomeReplayed or OutcomeConflict
	LostAck bool   // the sink answered 500 although it recorded the delivery
	// EventID and Kind attribute the delivery; empty if neither the body nor
	// the key identifies them (see attribute).
	EventID string
	Kind    string
}

// Effect is one distinct effect: what a real provider would have done once
// (one email sent). Keyed deliveries produce at most one per key; keyless
// deliveries produce one each.
type Effect struct {
	Seq     int // the Delivery.Seq that caused it
	Key     string
	Body    []byte
	At      time.Time
	EventID string
	Kind    string
}

// Conflict is a keyed request whose body differed from the key's first body.
type Conflict struct {
	Seq   int // the Delivery.Seq of the conflicting request
	Key   string
	First []byte
	Got   []byte
}

// Snapshot is a copy of everything recorded since the last Reset. Slices are
// in arrival order and safe to keep: later requests do not change them.
type Snapshot struct {
	Deliveries       []Delivery
	Effects          []Effect
	Conflicts        []Conflict
	InjectedFailures int // 503s answered before recording
	LostAcks         int // 500s answered after recording
}

// Sink is an http.Handler. Create it with New.
type Sink struct {
	mu    sync.Mutex
	cfg   Config
	rng   *rand.Rand
	byKey map[string]int // key -> index into effects
	snap  Snapshot
	now   func() time.Time
}

// New returns a sink with the given faults.
func New(cfg Config) *Sink {
	s := &Sink{now: time.Now}
	s.Reset(cfg)
	return s
}

// Reset forgets everything recorded and re-seeds the faults, so each seed of
// a chaos run starts from an empty consumer while the HTTP server (and the
// relay's connection to it) stays up.
func (s *Sink) Reset(cfg Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
	s.rng = rand.New(rand.NewSource(cfg.Seed))
	s.byKey = make(map[string]int)
	s.snap = Snapshot{}
}

// Snapshot returns a deep copy of what was recorded since the last Reset.
func (s *Sink) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := Snapshot{
		Deliveries:       make([]Delivery, len(s.snap.Deliveries)),
		Effects:          make([]Effect, len(s.snap.Effects)),
		Conflicts:        make([]Conflict, len(s.snap.Conflicts)),
		InjectedFailures: s.snap.InjectedFailures,
		LostAcks:         s.snap.LostAcks,
	}
	for i, d := range s.snap.Deliveries {
		d.Body = bytes.Clone(d.Body)
		out.Deliveries[i] = d
	}
	for i, e := range s.snap.Effects {
		e.Body = bytes.Clone(e.Body)
		out.Effects[i] = e
	}
	for i, c := range s.snap.Conflicts {
		c.First, c.Got = bytes.Clone(c.First), bytes.Clone(c.Got)
		out.Conflicts[i] = c
	}
	return out
}

func (s *Sink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		http.Error(w, "body too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	key := r.Header.Get(HeaderIdempotencyKey)

	s.mu.Lock()
	defer s.mu.Unlock()

	// The 503 is decided before anything is recorded: the request did not
	// reach the provider, so a retry is a first delivery, not a duplicate.
	if s.cfg.FailRate > 0 && s.rng.Float64() < s.cfg.FailRate {
		s.snap.InjectedFailures++
		http.Error(w, "injected failure", http.StatusServiceUnavailable)
		return
	}

	eventID, kind := attribute(key, body)
	d := Delivery{
		Seq: len(s.snap.Deliveries) + 1, Key: key, Body: body, At: s.now(),
		EventID: eventID, Kind: kind,
	}
	status := http.StatusOK
	if i, seen := s.byKey[key]; key != "" && seen {
		first := s.snap.Effects[i].Body
		if bytes.Equal(first, body) {
			d.Outcome = OutcomeReplayed
			w.Header().Set("Idempotent-Replayed", "true")
		} else {
			d.Outcome = OutcomeConflict
			s.snap.Conflicts = append(s.snap.Conflicts, Conflict{Seq: d.Seq, Key: key, First: first, Got: body})
			status = http.StatusUnprocessableEntity
		}
	} else {
		d.Outcome = OutcomeEffect
		if key != "" {
			s.byKey[key] = len(s.snap.Effects)
		}
		s.snap.Effects = append(s.snap.Effects, Effect{
			Seq: d.Seq, Key: key, Body: body, At: d.At, EventID: eventID, Kind: kind})
	}
	// Lost ack only on accepted deliveries: the effect (or the replay) is
	// recorded, but the sender sees a failure and will resend. A conflict
	// always answers 422 so the sender's permanent-error path stays testable.
	if d.Outcome != OutcomeConflict && s.cfg.LostAckRate > 0 && s.rng.Float64() < s.cfg.LostAckRate {
		d.LostAck = true
		s.snap.LostAcks++
		status = http.StatusInternalServerError
	}
	s.snap.Deliveries = append(s.snap.Deliveries, d)

	switch status {
	case http.StatusOK:
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"ok":true}`)
	case http.StatusUnprocessableEntity:
		http.Error(w, "idempotency key reused with a different body", status)
	default:
		http.Error(w, "injected lost ack (delivery was recorded)", status)
	}
}

// attribute returns the (event id, kind) a delivery is for. Body fields
// "event_id" and "kind" are the primary source (outbox.Writer.Enqueue stamps
// every payload with them, and a sender without keys has no other way to say
// which event a message belongs to); the key is parsed only as the fallback
// when the body lacks either field. The sink does not reject a key that
// disagrees with the body (it still answers 200); the chaos checker reports
// that as effect_key_mismatch.
func attribute(key string, body []byte) (eventID, kind string) {
	var fields struct {
		EventID string `json:"event_id"`
		Kind    string `json:"kind"`
	}
	if json.Unmarshal(body, &fields) == nil && fields.EventID != "" && fields.Kind != "" {
		return fields.EventID, fields.Kind
	}
	if ev, k, ok := outbox.ParseIdempotencyKey(key); ok {
		return ev, k
	}
	return "", ""
}
