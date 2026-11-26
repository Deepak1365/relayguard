package sim

import (
	"os/exec"
	"strings"
	"testing"
)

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
