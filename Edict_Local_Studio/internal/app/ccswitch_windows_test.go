package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSwitchSetup(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	config := filepath.Join(dir, "config.toml")
	check := func(installed bool, want string) {
		t.Helper()
		if got := switchSetup(installed, settings, config); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	check(false, "install")
	check(true, "configure")
	if err := os.WriteFile(settings, []byte(`{"currentProviderCodex":"abc"}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(true, "configure")
	if err := os.WriteFile(config, []byte("model = \"example\""), 0600); err != nil {
		t.Fatal(err)
	}
	check(true, "ready")
	check(false, "install")
	if err := os.WriteFile(settings, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(true, "configure")
}

func TestLocalSwitch(t *testing.T) {
	if os.Getenv("EDICT_TEST_SWITCH") != "1" {
		t.Skip("local CC Switch installation")
	}
	if got := new(Service).CCSwitchStatus(); got != "ready" {
		t.Fatalf("local setup: %s", got)
	}
}
