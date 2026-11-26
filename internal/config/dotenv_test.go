package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A variable that exists in the real environment wins over the file even when
// its value is empty: chaos relies on this to keep a supervised naive
// receiver's SINK_URL empty when .env sets one (phase 9 9d review).
func TestLoadDotEnvKeepsExistingEmptyValue(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	content := "RG_DOTENV_TEST_EMPTY=fromfile\nRG_DOTENV_TEST_UNSET=fromfile\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RG_DOTENV_TEST_EMPTY", "")
	t.Setenv("RG_DOTENV_TEST_UNSET", "x") // registers the restore
	os.Unsetenv("RG_DOTENV_TEST_UNSET")

	if err := LoadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	if v, ok := os.LookupEnv("RG_DOTENV_TEST_EMPTY"); !ok || v != "" {
		t.Errorf("existing empty variable = %q (set %v), want it kept empty", v, ok)
	}
	// Positive control: an unset variable is filled from the file.
	if v := os.Getenv("RG_DOTENV_TEST_UNSET"); v != "fromfile" {
		t.Errorf("unset variable = %q, want %q from the file", v, "fromfile")
	}
}
