package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopCodex(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"PATH", "LOCALAPPDATA", "USERPROFILE"} {
		t.Setenv(key, root)
	}
	if os.Getenv("EDICT_TEST_DESKTOP") == "" {
		t.Skip("requires installed Codex desktop")
	}
	path := new(Service).CodexPath()
	if !strings.HasSuffix(strings.ToLower(path), filepath.Join("app", "resources", "codex.exe")) {
		t.Fatalf("desktop CLI missing: %q", path)
	}
	t.Log(path)
}
