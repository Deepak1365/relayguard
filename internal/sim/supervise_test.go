package sim

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every worker and relay copy (up to 8 each) must get FAULT_SEEDs no other copy
// gets, for any start the guard allows and any seed, and no relay stream may
// reach the next seed's range (offset + starts < 100000).
func TestFaultSeedOffsetsDisjoint(t *testing.T) {
	// A 20-seed crash run needed 343 restarts for one worker; 1000 starts per
	// supervisor was judged too tight, so the spacing must not shrink.
	if SeedSpacing < 5000 {
		t.Errorf("SeedSpacing %d, want at least 5000", SeedSpacing)
	}
	type stream struct {
		kind string
		idx  int
	}
	// Streams are intervals [offset+1, offset+MaxStartsPerSupervisor]; check
	// them pairwise instead of enumerating values.
	type iv struct {
		s      stream
		lo, hi int64
	}
	var ivs []iv
	for i := 0; i < MaxSupervisors; i++ {
		o := WorkerSeedOffset(i)
		ivs = append(ivs, iv{stream{"worker", i}, faultSeed(0, o, 1), faultSeed(0, o, MaxStartsPerSupervisor)})
	}
	for j := 0; j < MaxSupervisors; j++ {
		o := RelaySeedOffsetFor(j)
		ivs = append(ivs, iv{stream{"relay", j}, faultSeed(0, o, 1), faultSeed(0, o, MaxStartsPerSupervisor)})
	}
	for a := range ivs {
		if ivs[a].hi >= 100000 {
			t.Errorf("%v reaches %d, the next seed's range", ivs[a].s, ivs[a].hi)
		}
		for b := a + 1; b < len(ivs); b++ {
			if ivs[a].lo <= ivs[b].hi && ivs[b].lo <= ivs[a].hi {
				t.Errorf("%v [%d,%d] overlaps %v [%d,%d]", ivs[a].s, ivs[a].lo, ivs[a].hi, ivs[b].s, ivs[b].lo, ivs[b].hi)
			}
		}
	}
	// Different seeds stay apart too: seed s+1's lowest stream is above seed
	// s's highest. Belt and braces: it follows from the < 100000 check above.
	if faultSeed(1, 0, 1) <= faultSeed(0, RelaySeedOffsetFor(MaxSupervisors-1), MaxStartsPerSupervisor) {
		t.Error("seed 1's first FAULT_SEED is not above seed 0's last")
	}
}

// Worker 0 and relay 0 keep exactly the offsets (and so FAULT_SEEDs) of runs
// before -workers/-relays existed.
func TestFirstCopyKeepsOldOffsets(t *testing.T) {
	if WorkerSeedOffset(0) != 0 || RelaySeedOffsetFor(0) != RelaySeedOffset {
		t.Fatalf("offsets %d, %d; want 0, %d", WorkerSeedOffset(0), RelaySeedOffsetFor(0), RelaySeedOffset)
	}
	if got := faultSeed(3, WorkerSeedOffset(0), 7); got != 300007 {
		t.Errorf("worker 0 FAULT_SEED %d, want 300007", got)
	}
	if got := faultSeed(3, RelaySeedOffsetFor(0), 1); got != 350001 {
		t.Errorf("relay 0 FAULT_SEED %d, want 350001", got)
	}
}

// A supervisor at MaxStarts stops restarting and reports Err instead of using
// a seed that belongs to the next supervisor. The program does not exist, so
// every start fails at once and the loop reaches the limit quickly.
func TestSupervisorStopsAtMaxStarts(t *testing.T) {
	s := &Supervisor{
		Path:      filepath.Join(t.TempDir(), "no-such-program"),
		LogPath:   filepath.Join(t.TempDir(), "sup.log"),
		MaxStarts: 3,
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for s.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	s.Stop()
	if s.Err() == nil {
		t.Fatal("no Err after the start limit")
	}
	if got := s.Restarts(); got != 2 {
		t.Errorf("Restarts = %d, want 2 (3 starts, none beyond MaxStarts)", got)
	}
}

// MaxStarts 0 means no limit: Err stays nil.
func TestSupervisorNoLimitByDefault(t *testing.T) {
	s := &Supervisor{
		Path:    filepath.Join(t.TempDir(), "no-such-program"),
		LogPath: filepath.Join(t.TempDir(), "sup.log"),
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for s.Restarts() < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	s.Stop()
	if s.Err() != nil {
		t.Errorf("Err = %v, want nil without MaxStarts", s.Err())
	}
	if s.Restarts() < 2 {
		t.Errorf("Restarts = %d, want at least 2 within 10s", s.Restarts())
	}
}

// envValues returns every value of key in env (keys compared case-insensitively,
// as Windows does).
func envValues(env []string, key string) []string {
	var vals []string
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, key) {
			vals = append(vals, v)
		}
	}
	return vals
}

// The supervised process must see ExtraEnv over the inherited environment, so
// chaos can force SINK_URL empty without -outbox even when .env set it (phase 9
// 9d review). Checked on the environment os/exec actually runs the child with
// (Cmd.Environ dedups duplicate keys), not only on the list we build.
func TestChildEnvExtraOverridesInherited(t *testing.T) {
	t.Setenv("SINK_URL", "http://inherited.invalid/")
	t.Setenv("FAULT_CRASH_RATE", "1")
	s := &Supervisor{ExtraEnv: []string{"SINK_URL="}, CrashRate: 0.25, Seed: 1}
	cmd := exec.Command("relayguard-child-env-test")
	cmd.Env = s.childEnv(1)
	env := cmd.Environ()

	if got := envValues(env, "SINK_URL"); len(got) != 1 || got[0] != "" {
		t.Errorf("child SINK_URL values %q, want exactly one empty value", got)
	}
	if got := envValues(env, "FAULT_CRASH_RATE"); len(got) != 1 || got[0] != "0.25" {
		t.Errorf("child FAULT_CRASH_RATE values %q, want exactly [0.25]", got)
	}
}
