package loadgen

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
)

// PlainWorkerEnv is the environment of a load-test worker: the inherited one
// with every fault switch pinned OFF. FAULT_*= and WORKER_CRASH_AFTER_GRANT are
// removed from the inherited list and then set explicitly to "off" values:
// the worker also reads .env, which only fills variables that are unset, so an
// explicit off value is what keeps a stray fault setting there from reaching a
// load run. (os/exec keeps the last value of a duplicate key.)
func PlainWorkerEnv(environ []string) []string {
	var env []string
	for _, kv := range environ {
		if strings.HasPrefix(kv, "FAULT_") || strings.HasPrefix(kv, "WORKER_CRASH_AFTER_GRANT=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "FAULT_CRASH_RATE=0", "FAULT_POISON=0", "WORKER_CRASH_AFTER_GRANT=0")
}

// ErrWorkerExited wraps every error delivered on Failed, so callers can tell a
// dead worker (the run describes a different configuration: no RESULT line)
// from other failures.
var ErrWorkerExited = errors.New("worker exited before the run ended")

// WorkerSet is a group of plain worker processes started once and never
// restarted. A load run whose worker died would report a throughput for a
// different configuration, so an exit is reported through Failed and the run
// must fail. (sim.Supervisor is built for crash tests: it restarts, kills and
// seeds faults, none of which a load run wants.)
type WorkerSet struct {
	cmds     []*exec.Cmd
	logs     []*os.File
	failed   chan error
	mu       sync.Mutex
	stopping bool
	wg       sync.WaitGroup
}

// StartWorkers starts n copies of the worker binary at path. Each one logs to
// logPrefix + "-<i>.log".
func StartWorkers(path string, n int, logPrefix string, environ []string) (*WorkerSet, error) {
	w := &WorkerSet{failed: make(chan error, n)}
	for i := 0; i < n; i++ {
		logPath := fmt.Sprintf("%s-%d.log", logPrefix, i)
		lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			w.Stop()
			return nil, fmt.Errorf("open worker log %s: %w", logPath, err)
		}
		cmd := exec.Command(path)
		cmd.Env = environ
		cmd.Stdout = lf
		cmd.Stderr = lf
		if err := cmd.Start(); err != nil {
			lf.Close()
			w.Stop()
			return nil, fmt.Errorf("start worker %d (%s): %w", i, path, err)
		}
		w.cmds = append(w.cmds, cmd)
		w.logs = append(w.logs, lf)
		w.wg.Add(1)
		go func(i int, cmd *exec.Cmd) {
			defer w.wg.Done()
			err := cmd.Wait()
			w.mu.Lock()
			stopping := w.stopping
			w.mu.Unlock()
			if !stopping {
				w.failed <- fmt.Errorf("worker %d: %w (err=%v); see its log", i, ErrWorkerExited, err)
			}
		}(i, cmd)
	}
	return w, nil
}

// Failed delivers one error per worker that exited while the set was running.
func (w *WorkerSet) Failed() <-chan error { return w.failed }

// Stop kills the workers this set started, by process handle, and waits.
func (w *WorkerSet) Stop() {
	w.mu.Lock()
	w.stopping = true
	for _, c := range w.cmds {
		if c.Process != nil {
			c.Process.Kill()
		}
	}
	w.mu.Unlock()
	w.wg.Wait()
	for _, f := range w.logs {
		f.Close()
	}
}
