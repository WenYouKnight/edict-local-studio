package app

import (
	"os"
	"path/filepath"
	"strings"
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
	if err := os.WriteFile(settings, []byte(`{"currentProviderClaude":"claude"}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(true, "ready")
}

func TestReadCurrentProvider(t *testing.T) {
	tool, provider := readCurrentProvider([]byte(`{"currentProviderClaude":"claude-3","currentProviderCodex":"gpt"}`))
	if tool != "Codex" || provider != "gpt" {
		t.Fatalf("got %q/%q", tool, provider)
	}
	tool, provider = readCurrentProvider([]byte(`{"currentProvider":{"name":"兼容服务","id":"local"}}`))
	if tool != "通用服务" || provider != "兼容服务" {
		t.Fatalf("object got %q/%q", tool, provider)
	}
}

func TestReadCurrentProviderPrefersCodexWhenMultipleToolsAreConfigured(t *testing.T) {
	tool, provider := readCurrentProvider([]byte(`{"currentProviderClaude":"claude","currentProviderCodex":"gpt2"}`))
	if tool != "Codex" || provider != "gpt2" {
		t.Fatalf("got %q/%q, want Codex/gpt2", tool, provider)
	}
}

func TestLocalSwitch(t *testing.T) {
	if os.Getenv("EDICT_TEST_SWITCH") != "1" {
		t.Skip("local CC Switch installation")
	}
	if got := new(Service).CCSwitchStatus(); !strings.HasPrefix(got, "ready|") {
		t.Fatalf("local setup: %s", got)
	}
}
