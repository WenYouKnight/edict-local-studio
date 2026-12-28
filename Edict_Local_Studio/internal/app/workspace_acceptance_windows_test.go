package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

func TestWorkspaceAcceptance(t *testing.T) {
	dir := t.TempDir()
	input := map[string]string{
		"go.mod":         "module sample\n\ngo 1.22\n",
		"sum.go":         "package sample\nfunc Sum(a,b int) int {return a-b}\n",
		"sdk/private.go": "package secret",
	}
	for name, body := range input {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	folders := []store.Folder{{Path: dir}, {Path: filepath.Join(dir, "sdk")}}
	tree, err := openSources(t.Context(), folders[0], folders, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.root.Close()
	if len(tree.files) != 2 {
		t.Fatal("unexpected scope")
	}
	for _, name := range []string{"../outside.go", "sdk/new.go", "C:/unexpected.go", "sum.go:other.go", ".git/file.go", "sUm.go", "CON.go"} {
		if _, err := tree.prepare([]codeEdit{{Path: name, After: "package sample"}}); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	edits := []codeEdit{
		{Path: "sum.go", Before: "a-b", After: "a+b"},
		{Path: "sum_test.go", After: `package sample
import ("testing";"os")
func TestSum(t *testing.T){
 if Sum(1,2)!=3 {t.Fatal("wrong result")}
 if os.WriteFile("outside.txt",[]byte("unexpected"),0600)==nil {t.Fatal("host access")}
}`},
	}
	planJSON, err := json.Marshal(codePlan{Edits: edits})
	if err != nil {
		t.Fatal(err)
	}
	text, err := json.Marshal(string(planJSON))
	if err != nil {
		t.Fatal(err)
	}
	events := `{"id":2,"result":{"thread":{"id":"test"},"isolatedDynamicTools":true}}
{"id":3,"result":{"turn":{"id":"a"}}}
{"method":"item/completed","params":{"threadId":"test","turnId":"a","item":{"type":"agentMessage","text":` + string(text) + `}}}
{"method":"turn/completed","params":{"threadId":"test","turn":{"id":"a","status":"completed"}}}`
	var requests bytes.Buffer
	plan, err := propose(codexClient{json.NewEncoder(&requests), bufio.NewScanner(strings.NewReader(events))}, "修复加法")
	if err != nil {
		t.Fatal(err)
	}
	changes, err := tree.prepare(plan.Edits)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range changes {
		if err = tree.write(name, body); err != nil {
			t.Fatal(err)
		}
		got, err := tree.read(name)
		if err != nil || got != body {
			t.Fatalf("wrong write %v", err)
		}
		tree.files[name] = got
	}
	if err = os.WriteFile(filepath.Join(dir, "sum.go"), []byte("manual edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = tree.write("sum.go", "Overwrite"); err == nil {
		t.Fatal("overwrote concurrent change")
	}
	external := filepath.Join(t.TempDir(), "outside.go")
	if err = os.WriteFile(external, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Link(external, filepath.Join(dir, "alias.go")); err != nil {
		t.Skipf("hard links unavailable in test environment: %v", err)
	}
	if _, err = tree.read("alias.go"); err == nil {
		t.Fatal("read hard link")
	}
	if err = tree.write("alias.go", "overwrite"); err == nil {
		t.Fatal("wrote hard link")
	}
	if testing.Short() {
		return
	}
	result, err := runGoTests(t.Context(), t.TempDir(), tree.files)
	if err != nil || !strings.Contains(result, "1 项通过") {
		t.Fatalf("test evidence %q: %v", result, err)
	}
	tree.files["sum.go"] = input["sum.go"]
	if _, err = runGoTests(t.Context(), t.TempDir(), tree.files); err == nil || !strings.Contains(err.Error(), "wrong result") {
		t.Fatalf("missing failure %v", err)
	}
}
