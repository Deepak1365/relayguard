package sim

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Supervisor runs a program (the worker or the naive receiver), restarts it
// whenever it exits, and can hard-kill it at random moments. Each start gets a
// different FAULT_SEED so a crash is never replayed at the same point forever.
type Supervisor struct {
	Path         string
	LogPath      string
	CrashRate    float64       // passed to the program as FAULT_CRASH_RATE
	KillInterval time.Duration // average time between hard kills; 0 = none
	Seed         int64
	// SeedOffset separates the fault streams of two supervisors in one run
	// (worker and relay): FAULT_SEED is Seed*100000 + SeedOffset + starts, and
	// the kill timer is seeded with Seed + SeedOffset. 0 keeps the streams of
	// single-supervisor runs exactly as before.
	SeedOffset int64
	ExtraEnv   []string // e.g. WORKER_LEASE=1s, FAULT_POISON=1
	// MaxStarts, when > 0, is the most starts allowed. Reaching it stops the
	// restarts and sets Err instead of running on: another start would use a
	// FAULT_SEED inside the next supervisor's range. 0 = no limit.
	MaxStarts int

	mu     sync.Mutex
	cmd    *exec.Cmd
	starts int
	kills  int
	err    error
	cancel context.CancelFunc
	done   chan struct{}
}

// Err is non-nil once the supervisor stopped restarting because it reached
// MaxStarts. The run's result is then not trustworthy: the caller must fail.
func (s *Supervisor) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *Supervisor) Start() error {
	logFile, err := os.OpenFile(s.LogPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})
	go s.run(ctx, logFile)
	if s.KillInterval > 0 {
		go s.killRandomly(ctx)
	}
	return nil
}

func (s *Supervisor) run(ctx context.Context, logFile *os.File) {
	defer close(s.done)
	defer logFile.Close()
	for ctx.Err() == nil {
		s.mu.Lock()
		if s.MaxStarts > 0 && s.starts >= s.MaxStarts {
			s.err = fmt.Errorf("%s: reached %d starts, the limit that keeps FAULT_SEED streams apart; not restarting",
				s.Path, s.starts)
			s.mu.Unlock()
			fmt.Fprintf(logFile, "supervisor: %v\n", s.err)
			return
		}
		s.starts++
		cmd := exec.Command(s.Path)
		cmd.Env = s.childEnv(s.starts)
		cmd.Stdout = logFile
		cmd.Stderr = logFile
		err := cmd.Start()
		if err == nil {
			s.cmd = cmd
		}
		s.mu.Unlock()

		if err != nil {
			fmt.Fprintf(logFile, "supervisor: start failed: %v\n", err)
		} else {
			cmd.Wait()
			s.mu.Lock()
			s.cmd = nil
			s.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (s *Supervisor) killRandomly(ctx context.Context) {
	rng := rand.New(rand.NewSource(s.Seed + s.SeedOffset))
	for {
		wait := time.Duration(rng.Int63n(int64(2*s.KillInterval))) + time.Millisecond
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		s.mu.Lock()
		if s.cmd != nil && s.cmd.Process != nil {
			if s.cmd.Process.Kill() == nil {
				s.kills++
			}
		}
		s.mu.Unlock()
	}
}

// faultSeed is the FAULT_SEED of one start. Two supervisors in one run stay
// apart as long as offsets differ by more than either one's starts (see
// RelaySeedOffset).
func faultSeed(seed, offset int64, starts int) int64 {
	return seed*100000 + offset + int64(starts)
}

// RelaySeedOffset is the relay supervisor's SeedOffset. The worker's FAULT_SEEDs
// are Seed*100000 + 1, 2, ...; the relay's start at Seed*100000 + 50001, so
// they collide only after 50000 worker starts in one run (a 20-seed crash run
// has a few hundred).
const RelaySeedOffset = 50000

// SeedSpacing is the gap between the SeedOffsets of supervisors of the same
// kind (-workers / -relays). FAULT_SEED is Seed*100000 + offset + starts, so
// streams stay disjoint while every supervisor has fewer than SeedSpacing
// starts. A 20-seed crash run already needed 343 restarts for one worker, so
// 1000 would be tight; 5000 leaves a wide margin and fits 8 of each kind:
// workers use 0..35000 (+ starts < 40000 < RelaySeedOffset), relays use
// 50000..85000 (+ starts < 90000), so no offset reaches the next seed's range
// at 100000. MaxStartsPerSupervisor enforces the bound.
const SeedSpacing = 5000

// MaxStartsPerSupervisor is the Supervisor.MaxStarts chaos sets: starts stay in
// 1..SeedSpacing-1, so the highest FAULT_SEED stays below the next offset. That
// is one tighter than strictly needed (the next supervisor's first seed is
// offset+SeedSpacing+1); the spare value is deliberate margin.
const MaxStartsPerSupervisor = SeedSpacing - 1

// MaxSupervisors is the most worker (or relay) copies one run may start.
const MaxSupervisors = 8

// WorkerSeedOffset is the SeedOffset of worker i (0-based). Worker 0 keeps 0, so
// single-worker runs are unchanged.
func WorkerSeedOffset(i int) int64 { return int64(i) * SeedSpacing }

// RelaySeedOffsetFor is the SeedOffset of relay j (0-based). Relay 0 keeps
// RelaySeedOffset, so single-relay runs are unchanged.
func RelaySeedOffsetFor(j int) int64 { return RelaySeedOffset + int64(j)*SeedSpacing }

// Stop kills the program and stops restarting it.
func (s *Supervisor) Stop() {
	s.cancel()
	s.mu.Lock()
	if s.cmd != nil && s.cmd.Process != nil {
		s.cmd.Process.Kill()
	}
	s.mu.Unlock()
	<-s.done
}

// Restarts is how many times the program had to be started again.
func (s *Supervisor) Restarts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.starts == 0 {
		return 0
	}
	return s.starts - 1
}

func (s *Supervisor) Kills() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kills
}

// childEnv is the environment of the start-th start: the inherited one, then
// ExtraEnv, then the fault settings. Order matters: os/exec keeps the LAST
// value of a duplicate key, so an ExtraEnv entry (e.g. an empty SINK_URL=)
// overrides an inherited one, including one chaos loaded from .env.
func (s *Supervisor) childEnv(start int) []string {
	return append(append(cleanEnv(), s.ExtraEnv...),
		fmt.Sprintf("FAULT_CRASH_RATE=%g", s.CrashRate),
		fmt.Sprintf("FAULT_SEED=%d", s.FaultSeedForStart(start)))
}

// FaultSeedForStart is the FAULT_SEED the start-th start (1-based) runs with.
// Exported so chaos can test that each copy it builds gets its own stream.
func (s *Supervisor) FaultSeedForStart(start int) int64 {
	return faultSeed(s.Seed, s.SeedOffset, start)
}

// cleanEnv drops the single-purpose crash switches so a leftover shell
// variable cannot make every start crash at the same point.
func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "WORKER_CRASH_AFTER_GRANT=") ||
			strings.HasPrefix(kv, "NAIVE_CRASH_AFTER_GRANT=") ||
			strings.HasPrefix(kv, "FAULT_") {
			continue
		}
		env = append(env, kv)
	}
	return env
}
