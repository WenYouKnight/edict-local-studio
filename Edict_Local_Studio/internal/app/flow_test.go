package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

func TestWorkspaceSelection(t *testing.T) {
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	root := t.TempDir()
	child := filepath.Join(root, "sdk")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(child, "private.go")
	if err := os.WriteFile(source, []byte("package sdk\nfunc restricted(){charge()}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(source, filepath.Join(root, "alias.go")); err != nil {
		t.Skipf("hard links unavailable in test environment: %v", err)
	}
	p, err := s.SaveProject(ctx, store.Project{Name: "目录隔离", Folders: []store.Folder{{Path: root}, {Path: child}}})
	if err != nil {
		t.Fatal(err)
	}
	key := p.Folders[0].ID + ":1"
	allow := func(string) bool { return true }
	result, err := s.analyzeFlow(ctx, p.ID, "restricted", []string{key}, nil, allow)
	if err != nil || len(result.Steps) != 0 {
		t.Fatalf("未选子目录内容泄漏 %v %v", result, err)
	}
	if _, err := s.analyzeFlow(ctx, p.ID, "restricted", []string{p.Folders[0].ID + ":2"}, nil, allow); err == nil {
		t.Fatal("接受错误目录修订")
	}
}

func TestFlowResumesOnlyReturningBranches(t *testing.T) {
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	api, sdk := t.TempDir(), t.TempDir()
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(sdk, "go.mod"), "module example.org/stock")
	write(filepath.Join(sdk, "check.go"), `package stock
func Check() bool {
 if offline { panic("offline") }
 return available
}`)
	write(filepath.Join(api, "main.go"), `package api
import "example.org/stock"
func submit(){ok:=stock.Check(); if ok {saveOrder()} }
func shadow(stock Checker){stock.Check(); continueOrder()}
func partial(){checkStock()}`)
	p, err := s.SaveProject(ctx, store.Project{Name: "跨目录", Folders: []store.Folder{{Path: api}, {Path: sdk}}})
	if err != nil {
		t.Fatal(err)
	}
	run := func(entry string) FlowResult {
		r, err := s.analyzeFlow(ctx, p.ID, entry, []string{p.Folders[0].ID + ":1", p.Folders[1].ID + ":1"}, nil, func(string) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := run("submit")
	count := 0
	for _, n := range r.Steps {
		if n.Label == "判断 · ok" {
			count++
			if n.Parent < 0 || r.Steps[n.Parent].Label != "返回 · available" || !strings.Contains(r.Steps[n.Parent].Evidence, "check.go") {
				t.Fatal(r)
			}
		}
	}
	if count != 1 {
		t.Fatal(r)
	}
	for _, step := range run("shadow").Steps {
		if strings.Contains(step.Evidence, "check.go") {
			t.Fatal("误将同名参数的方法解析为 SDK 函数", step)
		}
	}
	r = run("partial")
	if len(r.Warnings) == 0 || !strings.Contains(r.Steps[len(r.Steps)-1].Label, "待核实") {
		t.Fatal(r)
	}
}

func TestOrderFlowAcrossFolders(t *testing.T) {
	ctx := t.Context()
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	front, back := t.TempDir(), t.TempDir()
	if err = os.WriteFile(filepath.Join(front, "form.vue"), []byte(`<script setup lang="ts">
async function submitOrder() {
 if (!valid) return false;
 const result = await fetch('/order',{body: JSON.stringify(order),method:'POST'})
}
</script>`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(back, "api.go"), []byte(`package order
func setup(){ router.POST("/order",submit) }
func submit(){
 switch stock {
 case 0: return outOfStock()
 default: createOrder()
 }
 notify()
}`), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := s.SaveProject(ctx, store.Project{Name: "订单", Folders: []store.Folder{{Path: front}, {Path: back}}})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range p.Folders {
		ids = append(ids, fmt.Sprintf("%s:%d", f.ID, f.Revision))
	}
	run := func(allowBackend bool) FlowResult {
		count := 0
		result, err := s.analyzeFlow(ctx, p.ID, "submitOrder", ids, nil, func(msg string) bool {
			count++
			return allowBackend || !strings.Contains(msg, back)
		})
		if err != nil || count != 2 {
			t.Fatalf("授权次数 %d，错误 %v", count, err)
		}
		return result
	}
	partial := run(false)
	if len(partial.Steps) != 4 || len(partial.Warnings) == 0 {
		t.Fatalf("未正确隔离后端 %+v", partial)
	}
	full := run(true)
	var paths []string
	notifications := 0
	for _, n := range full.Steps {
		if n.Label == "notify()" {
			notifications++
		}
		path := n.Label
		if n.Parent >= 0 {
			path = paths[n.Parent] + " → " + path
		}
		paths = append(paths, path)
		if n.Evidence == "" {
			t.Fatal("缺少证据")
		}
	}
	all := strings.Join(paths, "\n")
	if !strings.Contains(all, "匹配 · 0 → 返回 · outOfStock()") || !strings.Contains(all, "其他情况 → createOrder() → notify()") || notifications != 1 || strings.Contains(all, "返回 · false →") {
		t.Fatalf("路径异常 %s", all)
	}
	history, err := s.ListFlowHistory(ctx, p.ID)
	if err != nil || len(history) != 2 || strings.Contains(history[0].Summary, "outOfStock") || strings.Contains(history[0].Summary, "!valid") {
		t.Fatal(history, err)
	}
}
