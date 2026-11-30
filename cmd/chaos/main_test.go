package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Deepak1365/relayguard/internal/sim"
)

// The results file must say whether the change_log check ran: "0
// violations" means something different with the check off.
func TestChangeLogCheckLine(t *testing.T) {
	cases := []struct {
		target  string
		enabled bool
		want    string
	}{
		{"relayguard", true, "- Change log check: on (changelog_* violation kinds)"},
		{"relayguard", false, "- Change log check: off (flag -changelog-check=false)"},
		{"naive", true, "- Change log check: n/a (the naive receiver writes no change_log)"},
		{"naive", false, "- Change log check: n/a (the naive receiver writes no change_log)"},
	}
	for _, c := range cases {
		if got := changeLogCheckLine(c.target, c.enabled); got != c.want {
			t.Errorf("changeLogCheckLine(%q, %v) = %q, want %q", c.target, c.enabled, got, c.want)
		}
	}
}

// -undo-all must be refused wherever its result could not mean what the
// header line claims. Each rejection case differs from the accepted one in
// one input only, so each rule is tested on its own.
func TestValidateUndoAll(t *testing.T) {
	cases := []struct {
		name, mode, target string
		changeLog          bool
		supervise          string
		wantErr            string // "" = accepted
	}{
		{"off", "", "naive", false, "", ""},
		{"newest", "newest", "relayguard", true, "bin/worker.exe", ""},
		{"random", "random", "relayguard", true, "bin/worker.exe", ""},
		{"bad mode", "oldest", "relayguard", true, "bin/worker.exe", "must be newest or random"},
		{"naive", "newest", "naive", true, "bin/naive.exe", "only applies to -target relayguard"},
		{"changelog off", "newest", "relayguard", false, "bin/worker.exe", "needs the change_log check"},
		{"unsupervised", "random", "relayguard", true, "", "needs -supervise"},
	}
	for _, c := range cases {
		err := validateUndoAll(c.mode, c.target, c.changeLog, c.supervise)
		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%s: %v, want accepted", c.name, err)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: %v, want an error containing %q", c.name, err, c.wantErr)
		}
	}
}

func TestUndoAllLine(t *testing.T) {
	want := "- Undo-all: random (after forward checks; asserts empty tables, all undone, changelog 0, probes refused, " +
		"outbox changed only by cancels and undo_notice retractions (compensation rules; sink side only with -outbox); " +
		"undo_refusals and Refusals count refusals in the undo loop only, not the probes' expected refusals)"
	if got := undoAllLine("random"); got != want {
		t.Errorf("undoAllLine = %q, want %q", got, want)
	}
}

// The undo columns appear only for -undo-all runs (other results files keep
// their format), and line up with the header. The per-seed compensation
// columns (Retractions, Cancellations, Unmatched) show "-" when the phase
// produced no measures.
func TestResultsTableUndoColumns(t *testing.T) {
	r := runResult{seed: 3, events: 10, deliveries: 12, inbox: map[string]int{"undone": 9},
		undo: &sim.UndoReport{Undone: 9, Refusals: 4, Passes: 3},
		comp: &sim.CompensationMeasures{Compensations: 7, Cancellations: 2, RetractionsUnmatched: 1}}
	if got, want := tableRow(r, true, false), "| 3 | 10 | 12 | 0 | 0 | undone=9 | 9 | 4 | 3 | 7 | 2 | 1 | 0 | - |\n"; got != want {
		t.Errorf("undo row = %q, want %q", got, want)
	}
	r.comp = nil
	if got, want := tableRow(r, true, false), "| 3 | 10 | 12 | 0 | 0 | undone=9 | 9 | 4 | 3 | - | - | - | 0 | - |\n"; got != want {
		t.Errorf("undo row without measures = %q, want %q", got, want)
	}
	r.undo = nil
	if got, want := tableRow(r, false, false), "| 3 | 10 | 12 | 0 | 0 | undone=9 | 0 | - |\n"; got != want {
		t.Errorf("plain row = %q, want %q", got, want)
	}
	for _, undo := range []bool{false, true} {
		cols := strings.Count(strings.SplitN(tableHeader(undo, false), "\n", 2)[0], "|")
		r.undo = &sim.UndoReport{}
		if got := strings.Count(tableRow(r, undo, false), "|"); got != cols {
			t.Errorf("undo=%v: row has %d '|', header %d", undo, got, cols)
		}
	}
	if strings.Contains(tableHeader(false, false), "Undone") ||
		!strings.Contains(tableHeader(true, false), "| Undone | Refusals | Passes | Retractions | Cancellations | Unmatched |") {
		t.Errorf("headers: %q / %q", tableHeader(false, false), tableHeader(true, false))
	}
}

func TestUndoLine(t *testing.T) {
	r := &sim.UndoReport{Mode: "random", Undone: 40, Refusals: 7, Passes: 3, Probes: 95,
		RefusalKinds: map[string]int{"referenced": 2, "later_event": 6}}
	want := "undo: mode=random undone=40 refusals=7 later_event=6 referenced=2 passes=3 probes=95 violations=1"
	if got := undoLine(r, 1); got != want {
		t.Errorf("undoLine = %q, want %q", got, want)
	}
}

// With events still pending after WaitIdle (a timeout), the worker may still
// be applying them, so the undo phase must not run, and the seed must fail
// with undo_skipped naming the pending count. Without -undo-all, or with
// nothing pending, nothing is skipped.
func TestUndoAllSkip(t *testing.T) {
	if _, skip := undoAllSkip("", map[string]int{"pending": 3}, 4); skip {
		t.Error("skipped without -undo-all")
	}
	if _, skip := undoAllSkip("newest", map[string]int{"done": 40, "dead": 2}, 0); skip {
		t.Error("skipped with nothing pending")
	}
	if _, skip := undoAllSkip("newest", nil, 0); skip {
		t.Error("skipped with no inbox counts")
	}
	v, skip := undoAllSkip("random", map[string]int{"done": 30, "pending": 3}, 0)
	if !skip || v.Kind != sim.KindUndoSkipped || v.Subject != "inbox" ||
		!strings.Contains(v.Detail, "3 events still pending") || !strings.Contains(v.Detail, "random") {
		t.Errorf("skip=%v violation %+v; want undo_skipped on inbox naming 3 pending and the mode", skip, v)
	}
}

// With -outbox, a timed-out outbox wait (rows left pending) means the relay
// may still be moving rows; the guard would report that motion as
// undo_outbox_changed and could hide a real undo fault behind it, so the
// phase is skipped too (review S3). Inbox pending wins: one violation.
func TestUndoAllSkipOutboxPending(t *testing.T) {
	v, skip := undoAllSkip("newest", map[string]int{"done": 40}, 5)
	if !skip || v.Kind != sim.KindUndoSkipped || v.Subject != "outbox" ||
		!strings.Contains(v.Detail, "5 outbox rows still pending") || !strings.Contains(v.Detail, "newest") {
		t.Errorf("skip=%v violation %+v; want undo_skipped on outbox naming 5 pending and the mode", skip, v)
	}
	if v, skip := undoAllSkip("newest", map[string]int{"pending": 2}, 5); !skip || v.Subject != "inbox" {
		t.Errorf("both pending: skip=%v subject %q, want inbox", skip, v.Subject)
	}
}

// The compensation fields come after the established undo fields, each
// key=value once, so the CI gate (by-name parser) and older readers still
// find every field.
func TestUndoResultFields(t *testing.T) {
	c := sim.CompensationMeasures{Compensations: 31, Cancellations: 4, RetractionsUnmatched: 2}
	want := " undone=40 undo_refusals=7 undo_skipped=2 compensations=31 cancellations=4 retractions_unmatched=2"
	if got := undoResultFields(40, 7, 2, c); got != want {
		t.Errorf("undoResultFields = %q, want %q", got, want)
	}
}

func TestCompensationLine(t *testing.T) {
	c := &sim.CompensationMeasures{Compensations: 31, Cancellations: 4, RetractionsUnmatched: 2}
	want := "compensation: retractions=31 cancellations=4 retractions_unmatched=2"
	if got := compensationLine(c); got != want {
		t.Errorf("compensationLine = %q, want %q", got, want)
	}
}

// A skipped seed shows as skipped, not as zeros of a phase that ran: the
// table says "skipped", the console says undone=0, and it counts as one
// violation of the seed.
func TestUndoSkippedDisplay(t *testing.T) {
	v, _ := undoAllSkip("newest", map[string]int{"pending": 2}, 0)
	r := runResult{seed: 4, events: 10, deliveries: 12, inbox: map[string]int{"done": 8, "pending": 2},
		violations: []sim.Violation{v}, undoSkipped: true, undoViol: 1}
	if got, want := tableRow(r, true, false), "| 4 | 10 | 12 | 0 | 0 | done=8 pending=2 | skipped | - | - | - | - | - | 1 | undo_skipped=1 |\n"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
	if got := undoSkippedLine(); !strings.Contains(got, "skipped") || !strings.Contains(got, "undone=0") {
		t.Errorf("console line %q", got)
	}
}

// -outbox and its companions are refused wherever the run could not mean
// what it says. Each rejection differs from an accepted case in one input.
func TestValidateOutbox(t *testing.T) {
	ok := outboxOptions{enabled: true, target: "relayguard", superviseRelay: "bin/relay.exe",
		failRate: 0.1, lostAckRate: 0.1, changeLogCheck: true, lease: time.Second}
	cases := []struct {
		name    string
		change  func(o *outboxOptions)
		wantErr string
	}{
		{"full", func(o *outboxOptions) {}, ""},
		{"off", func(o *outboxOptions) { *o = outboxOptions{target: "naive", lease: time.Second} }, ""},
		{"outbox without relay (external relay)", func(o *outboxOptions) { o.superviseRelay = "" }, ""},
		{"rates 0 and 1", func(o *outboxOptions) { o.failRate, o.lostAckRate = 0, 1 }, ""},
		{"relay without outbox", func(o *outboxOptions) { o.enabled, o.failRate, o.lostAckRate = false, 0, 0 }, "-supervise-relay needs -outbox"},
		{"relay with naive", func(o *outboxOptions) { o.target = "naive" }, "-supervise-relay only applies to -target relayguard"},
		{"outbox with naive, supervised", func(o *outboxOptions) { o.target, o.superviseRelay, o.supervise = "naive", "", "bin/naive.exe" }, ""},
		{"outbox with naive, not supervised", func(o *outboxOptions) { o.target, o.superviseRelay = "naive", "" }, "-target naive needs -supervise"},
		{"relay with naive, supervised", func(o *outboxOptions) { o.target, o.supervise = "naive", "bin/naive.exe" }, "-supervise-relay only applies to -target relayguard"},
		{"fail rate > 1", func(o *outboxOptions) { o.failRate = 1.5 }, "-sink-fail-rate must be between 0 and 1"},
		{"fail rate < 0", func(o *outboxOptions) { o.failRate = -0.1 }, "-sink-fail-rate must be between 0 and 1"},
		{"fail rate NaN", func(o *outboxOptions) { o.failRate = math.NaN() }, "-sink-fail-rate must be between 0 and 1"},
		{"lost-ack rate > 1", func(o *outboxOptions) { o.lostAckRate = 2 }, "-sink-lost-ack-rate must be between 0 and 1"},
		{"rates without outbox", func(o *outboxOptions) { o.enabled, o.superviseRelay = false, "" }, "need -outbox"},
		{"changelog check off", func(o *outboxOptions) { o.changeLogCheck = false }, "-changelog-check=false"},
		{"lease too short", func(o *outboxOptions) { o.lease = time.Nanosecond }, "too short for the relay"},
		{"relay overrides", func(o *outboxOptions) {
			o.relayCrashRate, o.relayKillInterval, o.relayCrashRateSet, o.relayKillIntervalSet = 0.05, 5*time.Second, true, true
		}, ""},
		{"relay overrides 0 and 1", func(o *outboxOptions) { o.relayCrashRate, o.relayCrashRateSet = 1, true; o.relayKillIntervalSet = true }, ""},
		{"relay crash rate without relay", func(o *outboxOptions) { o.superviseRelay, o.relayCrashRateSet = "", true }, "-relay-crash-rate and -relay-kill-interval need -supervise-relay"},
		{"relay kill interval without relay", func(o *outboxOptions) { o.superviseRelay, o.relayKillIntervalSet = "", true }, "need -supervise-relay"},
		{"relay crash rate > 1", func(o *outboxOptions) { o.relayCrashRate, o.relayCrashRateSet = 1.5, true }, "-relay-crash-rate must be between 0 and 1"},
		{"relay crash rate < 0", func(o *outboxOptions) { o.relayCrashRate, o.relayCrashRateSet = -0.1, true }, "-relay-crash-rate must be between 0 and 1"},
		{"relay crash rate NaN", func(o *outboxOptions) { o.relayCrashRate, o.relayCrashRateSet = math.NaN(), true }, "-relay-crash-rate must be between 0 and 1"},
		{"relay kill interval < 0", func(o *outboxOptions) { o.relayKillInterval, o.relayKillIntervalSet = -time.Second, true }, "-relay-kill-interval must be 0 or more"},
	}
	for _, c := range cases {
		o := ok
		c.change(&o)
		err := validateOutbox(o)
		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%s: %v, want accepted", c.name, err)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: %v, want an error containing %q", c.name, err, c.wantErr)
		}
	}
}

// The relay refuses to start unless RELAY_LEASE > RELAY_SEND_TIMEOUT; the
// harness passes half the lease.
func TestRelayEnv(t *testing.T) {
	got := strings.Join(relayEnv("http://127.0.0.1:8091/", time.Second), " ")
	want := "SINK_URL=http://127.0.0.1:8091/ RELAY_LEASE=1s RELAY_SEND_TIMEOUT=500ms"
	if got != want {
		t.Errorf("relayEnv = %q, want %q", got, want)
	}
}

// SINK_URL must always be passed, empty without -outbox: a SINK_URL in .env
// (inherited through the harness's own environment) would otherwise switch on
// the naive receiver's sender in runs that did not ask for it.
func TestSuperviseEnvAlwaysPassesSinkURL(t *testing.T) {
	got := strings.Join(superviseEnv(time.Second, false, ""), " ")
	if want := "WORKER_LEASE=1s SINK_URL="; got != want {
		t.Errorf("superviseEnv = %q, want %q", got, want)
	}
	got = strings.Join(superviseEnv(time.Second, true, "http://127.0.0.1:8091/"), " ")
	if want := "WORKER_LEASE=1s SINK_URL=http://127.0.0.1:8091/ FAULT_POISON=1"; got != want {
		t.Errorf("superviseEnv = %q, want %q", got, want)
	}
}

// Without -outbox the RESULT line keeps the exact format earlier results
// files quote and the CI gate parses.
func TestResultLineWithoutOutbox(t *testing.T) {
	got := resultLine("relayguard", 3, 0, 0, 35, 4, "")
	if want := "RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=35 hard_kills=4"; got != want {
		t.Errorf("RESULT = %q, want %q", got, want)
	}
	got = resultLine("relayguard", 2, 0, 0, 30, 3, undoResultFields(10, 1, 0, sim.CompensationMeasures{Cancellations: 10}))
	if want := "RESULT target=relayguard seeds=2 failing_seeds=0 violations=0 restarts=30 hard_kills=3 undone=10 undo_refusals=1 undo_skipped=0" +
		" compensations=0 cancellations=10 retractions_unmatched=0"; got != want {
		t.Errorf("RESULT = %q, want %q", got, want)
	}
}

// With -outbox the fields are appended after the established ones, each
// key=value once, so a by-name parser finds them all.
func TestResultLineWithOutbox(t *testing.T) {
	m := sim.OutboxMeasures{Rows: 70, RawDeliveries: 90, Effects: 70, Absorbed: 20}
	got := resultLine("relayguard", 3, 0, 0, 35, 4, outboxResultFields(m, 12, 2))
	want := "RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=35 hard_kills=4" +
		" outbox_rows=70 raw_deliveries=90 effects=70 duplicates_absorbed=20 relay_restarts=12 relay_kills=2"
	if got != want {
		t.Errorf("RESULT = %q, want %q", got, want)
	}
}

// The results table without -outbox is byte-identical to the format before
// phase 9; the outbox columns line up with their header.
func TestResultsTableOutboxColumns(t *testing.T) {
	if got, want := tableHeader(false, false), "| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Violations | Kinds |\n"+
		"|---|---|---|---|---|---|---|---|\n"; got != want {
		t.Errorf("plain header = %q, want %q", got, want)
	}
	if got, want := tableHeader(true, false), "| Seed | Events | Deliveries | Provider retries | Gave up | Inbox | Undone | Refusals | Passes | Retractions | Cancellations | Unmatched | Violations | Kinds |\n"+
		"|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n"; got != want {
		t.Errorf("undo header = %q, want %q", got, want)
	}
	r := runResult{seed: 3, events: 10, deliveries: 12, inbox: map[string]int{"done": 10},
		outbox: &sim.OutboxMeasures{Rows: 9, RawDeliveries: 11, Effects: 9, Absorbed: 2}}
	if got, want := tableRow(r, false, false), "| 3 | 10 | 12 | 0 | 0 | done=10 | 0 | - |\n"; got != want {
		t.Errorf("plain row = %q, want %q", got, want)
	}
	if got, want := tableRow(r, false, true), "| 3 | 10 | 12 | 0 | 0 | done=10 | 9 | 11 | 9 | 2 | 0 | - |\n"; got != want {
		t.Errorf("outbox row = %q, want %q", got, want)
	}
	for _, undo := range []bool{false, true} {
		for _, ob := range []bool{false, true} {
			cols := strings.Count(strings.SplitN(tableHeader(undo, ob), "\n", 2)[0], "|")
			for _, m := range []*sim.OutboxMeasures{nil, {}} {
				r.outbox = m
				if got := strings.Count(tableRow(r, undo, ob), "|"); got != cols {
					t.Errorf("undo=%v outbox=%v measures=%v: row has %d '|', header %d", undo, ob, m != nil, got, cols)
				}
			}
		}
	}
}

// The naive target keeps its established RESULT line and results file without
// -outbox (CI's N1 gate parses it); with -outbox it uses the same field names as
// relayguard, with the honest zeros (no outbox rows, no relay).
func TestNaiveOutputWithAndWithoutOutbox(t *testing.T) {
	got := resultLine("naive", 3, 3, 60, 35, 1, "")
	if want := "RESULT target=naive seeds=3 failing_seeds=3 violations=60 restarts=35 hard_kills=1"; got != want {
		t.Errorf("RESULT = %q, want %q", got, want)
	}
	m := sim.OutboxMeasures{RawDeliveries: 40, Effects: 40}
	got = resultLine("naive", 3, 3, 80, 35, 1, outboxResultFields(m, 0, 0))
	want := "RESULT target=naive seeds=3 failing_seeds=3 violations=80 restarts=35 hard_kills=1" +
		" outbox_rows=0 raw_deliveries=40 effects=40 duplicates_absorbed=0 relay_restarts=0 relay_kills=0"
	if got != want {
		t.Errorf("RESULT with outbox = %q, want %q", got, want)
	}

	path := filepath.Join(t.TempDir(), "n.md")
	r := runResult{seed: 1, events: 5, deliveries: 6}
	if err := writeMarkdown(path, "naive", []string{"- Meta: x"}, []runResult{r}, 0, 0, 1, 0, false, false); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(strings.ToLower(s), "outbox") || !strings.Contains(s, tableHeader(false, false)) {
		t.Errorf("naive results file without -outbox:\n%s", s)
	}

	// Console line for naive without -outbox is the old one.
	if got := outboxCheckLine("naive", true, outboxOptions{target: "naive"}); got != "- Outbox check: n/a (the naive receiver writes no outbox)" {
		t.Errorf("naive without -outbox: %q", got)
	}
	if got := relayMetaLine(outboxOptions{target: "naive", enabled: true}, 0, 0); !strings.Contains(got, "no relay") {
		t.Errorf("naive relay meta line = %q", got)
	}
}

// A results file of a run without -outbox has no outbox line or column.
func TestWriteMarkdownWithoutOutbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.md")
	r := runResult{seed: 1, events: 5, deliveries: 6, inbox: map[string]int{"done": 5}}
	if err := writeMarkdown(path, "relayguard", []string{"- Meta: x"}, []runResult{r}, 0, 0, 1, 0, false, false); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(strings.ToLower(s), "outbox") || !strings.Contains(s, tableHeader(false, false)) {
		t.Errorf("results file without -outbox:\n%s", s)
	}
}

// The relay inherits the worker's fault load unless its own flag was given;
// an explicit 0 is an override (no faults), not "unset".
func TestResolveRelayFaults(t *testing.T) {
	cases := []struct {
		name         string
		o            outboxOptions
		wantRate     float64
		wantInterval time.Duration
	}{
		{"inherit both", outboxOptions{}, 0.1, 2 * time.Second},
		{"override both", outboxOptions{relayCrashRate: 0.05, relayKillInterval: 5 * time.Second,
			relayCrashRateSet: true, relayKillIntervalSet: true}, 0.05, 5 * time.Second},
		{"override rate only", outboxOptions{relayCrashRate: 0.05, relayCrashRateSet: true}, 0.05, 2 * time.Second},
		{"override interval only", outboxOptions{relayKillInterval: 5 * time.Second, relayKillIntervalSet: true}, 0.1, 5 * time.Second},
		{"explicit zero overrides", outboxOptions{relayCrashRateSet: true, relayKillIntervalSet: true}, 0, 0},
	}
	for _, c := range cases {
		o := c.o
		o.resolveRelayFaults(0.1, 2*time.Second)
		if o.relayCrashRate != c.wantRate || o.relayKillInterval != c.wantInterval {
			t.Errorf("%s: got rate %g interval %s, want %g %s", c.name, o.relayCrashRate, o.relayKillInterval, c.wantRate, c.wantInterval)
		}
	}
}

// Header and results file stay byte-identical without -supervise-relay and
// show the effective relay load with it.
func TestRelayFaultsInHeaderAndMeta(t *testing.T) {
	if got := relayHeaderSuffix(outboxOptions{enabled: true, relayCrashRate: 0.3}); got != "" {
		t.Errorf("header suffix without relay = %q, want empty", got)
	}
	if got := relayMetaLine(outboxOptions{lease: time.Second}, 0, 0); strings.Contains(got, "crash-rate") {
		t.Errorf("meta line without relay = %q", got)
	}
	o := outboxOptions{superviseRelay: "r", lease: time.Second, relayCrashRate: 0.05, relayKillInterval: 5 * time.Second}
	if got, want := relayHeaderSuffix(o), " relay-crash-rate=0.05 relay-kill-interval=5s"; got != want {
		t.Errorf("header suffix = %q, want %q", got, want)
	}
	if got := relayMetaLine(o, 3, 1); !strings.Contains(got, "crash-rate 0.05, kill-interval 5s") {
		t.Errorf("meta line = %q", got)
	}
}

func TestOutboxCheckLine(t *testing.T) {
	on := outboxOptions{enabled: true, failRate: 0.1, lostAckRate: 0.2}
	cases := []struct {
		target    string
		changeLog bool
		o         outboxOptions
		want      string
	}{
		{"naive", true, outboxOptions{}, "n/a"},
		{"naive", true, on, "naive, sink side only"},
		{"naive", true, on, "does not retry"},
		{"naive", true, on, "effect_duplicate and effect_unexpected, never missing"},
		{"naive", true, on, "does not isolate the key"},
		{"relayguard", false, outboxOptions{}, "off"},
		{"relayguard", true, outboxOptions{}, "DB side only"},
		{"relayguard", true, on, "sink-fail-rate 0.1, sink-lost-ack-rate 0.2"},
	}
	for _, c := range cases {
		if got := outboxCheckLine(c.target, c.changeLog, c.o); !strings.HasPrefix(got, "- Outbox check: ") || !strings.Contains(got, c.want) {
			t.Errorf("outboxCheckLine(%s, %v, %+v) = %q, want it to contain %q", c.target, c.changeLog, c.o, got, c.want)
		}
	}
	if got := relayMetaLine(outboxOptions{superviseRelay: "r", lease: time.Second}, 5, 1); !strings.Contains(got, "send timeout 500ms") {
		t.Errorf("relayMetaLine = %q", got)
	}
}

// -workers and -relays: 1..8, and more than one needs a supervisor to copy.
func TestValidateScale(t *testing.T) {
	cases := []struct {
		name                        string
		workers, relays             int
		target, supervise, relayBin string
		wantErr                     string
	}{
		{"defaults", 1, 1, "relayguard", "", "", ""},
		{"max", 8, 8, "relayguard", "bin/worker.exe", "bin/relay.exe", ""},
		{"workers 0", 0, 1, "relayguard", "bin/worker.exe", "", "-workers must be between 1 and 8"},
		{"workers 9", 9, 1, "relayguard", "bin/worker.exe", "", "-workers must be between 1 and 8"},
		{"relays 0", 1, 0, "relayguard", "", "", "-relays must be between 1 and 8"},
		{"relays 9", 1, 9, "relayguard", "", "bin/relay.exe", "-relays must be between 1 and 8"},
		{"workers without supervise", 2, 1, "relayguard", "", "", "-workers > 1 needs -supervise"},
		{"workers with naive", 2, 1, "naive", "bin/naive.exe", "", "does not apply to -target naive"},
		{"relays without supervise-relay", 1, 2, "relayguard", "bin/worker.exe", "", "-relays > 1 needs -supervise-relay"},
		{"one naive worker", 1, 1, "naive", "bin/naive.exe", "", ""},
	}
	for _, c := range cases {
		err := validateScale(c.workers, c.relays, c.target, c.supervise, c.relayBin)
		switch {
		case c.wantErr == "" && err != nil:
			t.Errorf("%s: %v, want accepted", c.name, err)
		case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
			t.Errorf("%s: %v, want an error containing %q", c.name, err, c.wantErr)
		}
	}
}

// workers=/relays= appear only when > 1 and only at the very end, so earlier
// RESULT lines and the CI gate (which parses by name) stay valid.
func TestResultLineScale(t *testing.T) {
	base := "RESULT target=relayguard seeds=3 failing_seeds=0 violations=0 restarts=35 hard_kills=4"
	m := sim.OutboxMeasures{Rows: 70, RawDeliveries: 90, Effects: 70, Absorbed: 20}
	cases := []struct {
		workers, relays int
		suffix, want    string
	}{
		{1, 1, "", base},
		{2, 1, "", base + " workers=2"},
		{1, 3, "", base + " relays=3"},
		{4, 8, "", base + " workers=4 relays=8"},
		{1, 1, outboxResultFields(m, 12, 2), base + " outbox_rows=70 raw_deliveries=90 effects=70 duplicates_absorbed=20 relay_restarts=12 relay_kills=2"},
		{2, 2, undoResultFields(10, 1, 0, sim.CompensationMeasures{Compensations: 10}) + outboxResultFields(m, 12, 2), base +
			" undone=10 undo_refusals=1 undo_skipped=0 compensations=10 cancellations=0 retractions_unmatched=0 outbox_rows=70 raw_deliveries=90 effects=70 duplicates_absorbed=20 relay_restarts=12 relay_kills=2 workers=2 relays=2"},
	}
	for _, c := range cases {
		got := resultLine("relayguard", 3, 0, 0, 35, 4, c.suffix+scaleFields(c.workers, c.relays))
		if got != c.want {
			t.Errorf("workers=%d relays=%d: %q, want %q", c.workers, c.relays, got, c.want)
		}
	}
}

// Index 0 keeps the paths CI uploads.
func TestSupervisorLogPath(t *testing.T) {
	cases := []struct {
		base string
		i    int
		want string
	}{
		{"supervised", 0, filepath.Join("bin", "supervised.log")},
		{"supervised", 2, filepath.Join("bin", "supervised-2.log")},
		{"relay-supervised", 0, filepath.Join("bin", "relay-supervised.log")},
		{"relay-supervised", 7, filepath.Join("bin", "relay-supervised-7.log")},
	}
	for _, c := range cases {
		if got := supervisorLogPath(c.base, c.i); got != c.want {
			t.Errorf("supervisorLogPath(%q, %d) = %q, want %q", c.base, c.i, got, c.want)
		}
	}
}

// The results file must say the kill rate is per process.
func TestScaleMetaLine(t *testing.T) {
	got := scaleMetaLine(3, 2, true)
	for _, want := range []string{"worker copies: 3", "relay copies: 2", "EACH process", "sums"} {
		if !strings.Contains(got, want) {
			t.Errorf("scaleMetaLine %q lacks %q", got, want)
		}
	}
	if got := scaleMetaLine(2, 1, false); !strings.Contains(got, "relay copies: n/a") {
		t.Errorf("unsupervised relay not stated: %q", got)
	}
}

// A supervisor that hit its start limit fails the run (chaos exits 2 on this).
func TestSupervisorsErr(t *testing.T) {
	if err := supervisorsErr(nil, nil); err != nil {
		t.Errorf("no supervisors: %v", err)
	}
	if err := supervisorsErr([]*sim.Supervisor{{}}, []*sim.Supervisor{{}}); err != nil {
		t.Errorf("healthy supervisors: %v", err)
	}
	s := &sim.Supervisor{Path: filepath.Join(t.TempDir(), "none"), LogPath: filepath.Join(t.TempDir(), "s.log"), MaxStarts: 1}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for s.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	s.Stop()
	if err := supervisorsErr([]*sim.Supervisor{{}}, []*sim.Supervisor{s}); err == nil {
		t.Error("a relay supervisor at its limit was not reported")
	}
}

// Every copy chaos builds must carry its own SeedOffset, the start limit and
// its own log file; otherwise two copies would crash in lockstep or share a
// log. Checked on the real construction path used by main.
func TestBuildSupervisorsPerCopySettings(t *testing.T) {
	const seed = 3
	ws, rs := buildSupervisors(supervisorSpec{
		workerPath: "w.exe", relayPath: "r.exe", workers: 8, relays: 8, seed: seed,
		crashRate: 0.2, relayCrashRate: 0.05,
		killInterval: 2 * time.Second, relayKillInterval: 5 * time.Second,
		workerEnv: []string{"W=1"}, relayEnv: []string{"R=1"},
	})
	if len(ws) != 8 || len(rs) != 8 {
		t.Fatalf("built %d workers, %d relays; want 8, 8", len(ws), len(rs))
	}
	for i, s := range ws {
		if s.SeedOffset != sim.WorkerSeedOffset(i) {
			t.Errorf("worker %d SeedOffset %d, want %d", i, s.SeedOffset, sim.WorkerSeedOffset(i))
		}
		if s.MaxStarts != sim.MaxStartsPerSupervisor {
			t.Errorf("worker %d MaxStarts %d, want %d", i, s.MaxStarts, sim.MaxStartsPerSupervisor)
		}
		if want := supervisorLogPath("supervised", i); s.LogPath != want {
			t.Errorf("worker %d LogPath %q, want %q", i, s.LogPath, want)
		}
	}
	for j, s := range rs {
		if s.SeedOffset != sim.RelaySeedOffsetFor(j) {
			t.Errorf("relay %d SeedOffset %d, want %d", j, s.SeedOffset, sim.RelaySeedOffsetFor(j))
		}
		if s.MaxStarts != sim.MaxStartsPerSupervisor {
			t.Errorf("relay %d MaxStarts %d, want %d", j, s.MaxStarts, sim.MaxStartsPerSupervisor)
		}
		if want := supervisorLogPath("relay-supervised", j); s.LogPath != want {
			t.Errorf("relay %d LogPath %q, want %q", j, s.LogPath, want)
		}
	}
	if ws[0].LogPath != filepath.Join("bin", "supervised.log") || rs[0].LogPath != filepath.Join("bin", "relay-supervised.log") {
		t.Errorf("index 0 log paths %q, %q; CI uploads bin/supervised.log and bin/relay-supervised.log", ws[0].LogPath, rs[0].LogPath)
	}
	if got := ws[0].FaultSeedForStart(1); got != seed*100000+1 {
		t.Errorf("worker 0 first FAULT_SEED %d, want %d", got, seed*100000+1)
	}
	if got := rs[0].FaultSeedForStart(1); got != seed*100000+50001 {
		t.Errorf("relay 0 first FAULT_SEED %d, want %d", got, seed*100000+50001)
	}
	// Worker and relay copies take their own kind's settings (distinct values
	// above, so a swap between the two kinds is caught).
	for i, s := range ws {
		if s.Path != "w.exe" || s.Seed != seed || s.CrashRate != 0.2 || s.KillInterval != 2*time.Second ||
			strings.Join(s.ExtraEnv, ",") != "W=1" {
			t.Errorf("worker %d settings Path=%q Seed=%d CrashRate=%v KillInterval=%v ExtraEnv=%v",
				i, s.Path, s.Seed, s.CrashRate, s.KillInterval, s.ExtraEnv)
		}
	}
	for j, s := range rs {
		if s.Path != "r.exe" || s.Seed != seed || s.CrashRate != 0.05 || s.KillInterval != 5*time.Second ||
			strings.Join(s.ExtraEnv, ",") != "R=1" {
			t.Errorf("relay %d settings Path=%q Seed=%d CrashRate=%v KillInterval=%v ExtraEnv=%v",
				j, s.Path, s.Seed, s.CrashRate, s.KillInterval, s.ExtraEnv)
		}
	}
	// A path left empty builds no copies of that kind.
	if ws, rs := buildSupervisors(supervisorSpec{workers: 2, relays: 2}); len(ws)+len(rs) != 0 {
		t.Errorf("empty paths built %d, %d supervisors", len(ws), len(rs))
	}
}
