package loadgen

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestMain doubles as the fake worker: StartWorkers runs the binary without
// arguments, so the child is this test binary with LOADGEN_HELPER set in its
// environment. "exit" dies at once; "sleep" lives until it is killed.
func TestMain(m *testing.M) {
	switch os.Getenv("LOADGEN_HELPER") {
	case "exit":
		os.Exit(3)
	case "sleep":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func helperEnv(mode string) []string {
	return append(os.Environ(), "LOADGEN_HELPER="+mode)
}

func TestWorkerExitFailsTheRun(t *testing.T) {
	ws, err := StartWorkers(os.Args[0], 1, filepath.Join(t.TempDir(), "w"), helperEnv("exit"))
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Stop()
	select {
	case err := <-ws.Failed():
		if !errors.Is(err, ErrWorkerExited) {
			t.Fatalf("Failed delivered %v, want an error wrapping ErrWorkerExited", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a worker that exited was not reported on Failed()")
	}
	select {
	case err := <-ws.Failed():
		t.Fatalf("second error for one worker: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestStopIsNotAFailure(t *testing.T) {
	ws, err := StartWorkers(os.Args[0], 2, filepath.Join(t.TempDir(), "w"), helperEnv("sleep"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // let the children start
	ws.Stop()
	select {
	case err := <-ws.Failed():
		t.Fatalf("a deliberate Stop was reported as a failure: %v", err)
	default:
	}
}
