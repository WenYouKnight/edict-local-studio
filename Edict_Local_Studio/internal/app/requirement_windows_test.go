package app

import (
	"context"
	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequirementEvidence(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "child")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	folders := []store.Folder{{ID: "a", Name: "api", Revision: 1, Path: dir}, {ID: "b", Name: "private", Revision: 1, Path: sub}}
	areas, err := selectAreas(folders, nil, []string{"a:1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".hidden.go", "child/hidden.go"} {
		if err = os.WriteFile(filepath.Join(dir, name), []byte("excluded"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = requirementEvidence(context.Background(), areas, folders, ""); err == nil {
		t.Fatal("empty scope should stop")
	}
	if err = os.WriteFile(filepath.Join(dir, "order.go"), []byte("package order\nfunc Pay(){}"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := requirementEvidence(context.Background(), areas, folders, "订单")
	if err != nil || !strings.Contains(got, "order.go") || !strings.Contains(got, "Pay") || strings.Contains(got, "excluded") || strings.Contains(got, dir) {
		t.Fatal(got, err)
	}
}
