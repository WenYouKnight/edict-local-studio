package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeStorage(t *testing.T) {
	old, active, data := t.TempDir(), t.TempDir(), t.TempDir()
	s, err := NewService(active)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(old, "data-location"), []byte(active), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(old, "OpenAI.dpapi"), []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = PrepareStorage(data, old); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{filepath.Join(data, "edict.db"), filepath.Join(data, "OpenAI.dpapi"), filepath.Join(active, "edict.db")} {
		if _, err = os.Stat(file); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(old, "data-location"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = PrepareStorage(data, old); err != nil {
		t.Fatal("reopened legacy data", err)
	}
	if err = PrepareStorage(t.TempDir(), old); err == nil {
		t.Fatal("lost database silently replaced")
	}
}

func TestInstallStorage(t *testing.T) {
	for _, path := range []string{"C:\\Edict", "c:\\other", "relative", "\\\\server\\share\\Edict"} {
		if _, err := InstallDataDir(path); err == nil {
			t.Fatal("unexpected destination", path)
		}
	}
	if got, err := InstallDataDir("E:\\Apps\\Edict"); err != nil || got != "E:\\Apps\\Edict\\data" {
		t.Fatal(got, err)
	}
	root := t.TempDir()
	legacy := filepath.Join(root, "old")
	data := filepath.Join(root, "data")
	if err := PrepareStorage(data, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("unexpected AppData write", err)
	}
	for _, dir := range []string{"temp", "webview", "exports", "backups", "restores"} {
		if info, err := os.Stat(filepath.Join(data, dir)); err != nil || !info.IsDir() {
			t.Fatal(dir, err)
		}
	}
}

func TestGeneratedFilesStayUnderInstall(t *testing.T) {
	data := t.TempDir()
	if err := PrepareStorage(data, ""); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"周报.md", "../outside.md", "C:\\Downloads\\test.md"} {
		path, err := s.SaveMarkdown(name, "sample")
		if err != nil || filepath.Dir(path) != filepath.Join(data, "exports") {
			t.Fatal(path, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "data-location"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if other, err := NewService(data); err == nil {
		other.Close()
		t.Fatal("unexpected external restore location")
	}
}
