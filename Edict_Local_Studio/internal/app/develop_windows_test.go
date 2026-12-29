package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"golang.org/x/sys/windows"
)

func TestAutomatedTestEventKind(t *testing.T) {
	tests := []struct {
		name           string
		report         string
		err            error
		failed         bool
		tested, passed int
		want           string
	}{
		{"success", "Go WASI report", nil, false, 2, 2, "自动测试通过"},
		{"test failure", "Go WASI report", fmt.Errorf("automatic test failed"), true, 2, 1, "自动测试失败"},
		{"partial directories", "Go WASI report 未执行：无测试", nil, false, 2, 1, "自动测试部分通过"},
		{"no tests", "Go WASI report 未执行：无测试", nil, false, 2, 0, "自动测试未执行"},
		{"test infrastructure failure", "Go WASI report", nil, false, 1, 0, ""},
		{"execution error", "Go WASI report", fmt.Errorf("snapshot changed"), false, 1, 0, ""},
		{"no test ran", "Go WASI report", nil, false, 0, 0, ""},
		{"no report", "", nil, false, 2, 2, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := automatedTestEventKind(tt.report, tt.err, tt.failed, tt.tested, tt.passed); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAppendFailureDiagnosticKeepsFailureStateWithinLimit(t *testing.T) {
	got := appendFailureDiagnostic("", "w1", strings.Repeat("x", 20000), 128)
	if len(got) > 128 || !strings.HasPrefix(got, "w1 ") {
		t.Fatalf("unexpected bounded diagnostic length=%d", len(got))
	}
}

func sampleDevelopment(t *testing.T) (*Service, store.Project, store.Task, []string) {
	t.Helper()
	ctx := t.Context()
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	p := store.Project{Name: "算术示例"}
	for _, name := range []string{"sum", "product"} {
		dir := t.TempDir()
		p.Folders = append(p.Folders, store.Folder{Name: name, Path: dir})
		want := 5
		if name == "product" {
			want = 6
		}
		for file, body := range map[string]string{
			"go.mod":       "module " + name + "\n\ngo 1.22\n",
			"calc.go":      "package sample\nfunc Calc(a,b int) int {return a-b}\n",
			"calc_test.go": fmt.Sprintf("package sample\nimport \"testing\"\nfunc TestCalc(t *testing.T){if Calc(2,3)!=%d {t.Fatal(\"wrong result\")}}\n", want),
		} {
			if err = os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	p, err = s.SaveProject(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, p.ID, "修正两个算术模块", "需求规格", `# 目标与背景
修复两个模块使用了错误运算符的问题。
# 范围与约束
仅修改各自 calc.go 中的 Calc 函数，保留现有测试，不新增文件。
# 预期行为
sum 模块返回 a+b，product 模块返回 a*b。
# 验收标准
- sum 中 Calc(2,3) 等于 5
- product 中 Calc(2,3) 等于 6`)
	if err != nil {
		t.Fatal(err)
	}
	doc, err = s.ConfirmDocument(ctx, doc.ID, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(ctx, p.ID, doc.Title, "", doc.ID, doc.Version)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.EditTask(ctx, task.ID, task.UpdatedAt, task.Title, "", store.TaskDetails{Priority: "标准", Impact: "simple", Department: "工程", Owner: "开发"}); err != nil {
		t.Fatal(err)
	}
	task, err = s.UpdateTaskStatus(ctx, task.ID, "in_progress")
	if err != nil {
		t.Fatal(err)
	}
	return s, p, task, []string{p.Folders[0].ID + ":1", p.Folders[1].ID + ":1"}
}

func approveSample(context.Context, string, string, string) bool { return true }

func TestCodexLiveDevelopment(t *testing.T) {
	if os.Getenv("EDICT_TEST_LIVE_CODE") != "once" {
		t.Skip("requires consent for one real coding request on synthetic modules")
	}
	s, p, task, keys := sampleDevelopment(t)
	if !strings.HasPrefix(s.CCSwitchStatus(), "ready|") {
		t.Fatal("CC Switch not ready")
	}
	calls := 0
	report, err := s.develop(t.Context(), task.ID, task.UpdatedAt, keys, nil, "", false, false, approveSample, func(ctx context.Context, prompt string) (codePlan, error) {
		calls++
		if calls > 1 || strings.Contains(prompt, ":\\") || strings.Contains(prompt, p.ID) {
			t.Fatal("unexpected request")
		}
		t.Log("submitting one synthetic coding request")
		return s.requestPlan(ctx, prompt)
	})
	t.Log(report)
	if err != nil || calls != 1 || !strings.Contains(report, "2/2 个目录测试通过") {
		t.Fatalf("live coding: %v", err)
	}
	for _, f := range p.Folders {
		data, e := os.ReadFile(filepath.Join(f.Path, "calc.go"))
		if e != nil || strings.Contains(string(data), "a-b") {
			t.Fatalf("%s was not updated", f.Name)
		}
	}
}

func TestCodexLiveDraft(t *testing.T) {
	if os.Getenv("EDICT_TEST_LIVE_DRAFT") != "once" {
		t.Skip("requires consent for one synthetic specification request")
	}
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !strings.HasPrefix(s.CCSwitchStatus(), "ready|") {
		t.Fatal("CC Switch not ready")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	prompt, err := exec.CommandContext(ctx, "node", "--experimental-strip-types", "--input-type=module", "-e",
		`import {developmentPrompt} from '../../frontend/src/taskStart.ts';process.stdout.write(developmentPrompt('修复示例 sum 模块 calc.go 的 Calc(a,b int) int，将误写的减法改成加法，只改函数体，保留现有测试，确保 Calc(2,3) 返回 5。'))`).Output()
	if err != nil {
		t.Fatal(err)
	}
	body, err := withCodex(ctx, findCodex(), t.TempDir(), func(c codexClient) (string, error) {
		thread, err := c.thread()
		if err != nil {
			return "", err
		}
		return c.turn(thread, string(prompt))
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.SaveProject(ctx, store.Project{Name: "示例"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.CreateDocument(ctx, p.ID, "算术", "需求规格", body)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "draft" {
		t.Fatal("must start as draft")
	}
	if _, err = s.CreateTask(ctx, p.ID, d.Title, "", d.ID, d.Version); err == nil {
		t.Fatal("draft passed gate")
	}
	if _, err = s.ConfirmDocument(ctx, d.ID, d.Version); err != nil {
		t.Fatal(err)
	}
	t.Log("model draft passed specification validation and draft gate")
}

func TestDevelopmentRepair(t *testing.T) {
	if testing.Short() {
		t.Skip("runs WASI twice")
	}
	s, p, task, keys := sampleDevelopment(t)
	live := os.Getenv("EDICT_TEST_LIVE_REPAIR") == "once"
	if live && !strings.HasPrefix(s.CCSwitchStatus(), "ready|") {
		t.Fatal("CC Switch not ready")
	}
	calls := 0
	report, err := s.develop(t.Context(), task.ID, task.UpdatedAt, keys[:1], nil, "只处理 sum 模块的 Calc 加法。", false, true, approveSample, func(ctx context.Context, prompt string) (codePlan, error) {
		calls++
		if calls > 2 || strings.Contains(prompt, ":\\") || strings.Contains(prompt, p.ID) {
			t.Fatal("unexpected request")
		}
		if calls == 1 {
			// Inject a bad first proposal to exercise the actual WASI failure path.
			return codePlan{Edits: []codeEdit{{Workspace: "w1", Path: "calc.go", Before: "a-b", After: "a*b"}}}, nil
		}
		if !strings.Contains(prompt, "wrong result") || !strings.Contains(prompt, "return a*b") {
			t.Fatal("missing diagnostic or updated snapshot")
		}
		if live {
			t.Log("submitting one real repair request after a synthetic first proposal")
			return s.requestPlan(ctx, prompt)
		}
		return codePlan{Edits: []codeEdit{{Workspace: "w1", Path: "calc.go", Before: "a*b", After: "a+b"}}}, nil
	})
	t.Log(report)
	if err != nil || calls != 2 || !strings.Contains(report, "0/1 个目录测试通过") || !strings.Contains(report, "1/1 个目录测试通过") {
		t.Fatalf("repair: %v", err)
	}
}

func TestDevelopmentBoundaries(t *testing.T) {
	s, p, task, keys := sampleDevelopment(t)
	ctx := t.Context()
	reject := func(context.Context, string) (codePlan, error) {
		t.Fatal("unexpected model request")
		return codePlan{}, nil
	}
	for _, bad := range [][]string{nil, {"stale:1"}, {p.Folders[0].ID + ":2"}, {keys[0], keys[0]}} {
		if _, err := s.develop(ctx, task.ID, task.UpdatedAt, bad, nil, "", false, false, approveSample, reject); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, err := s.develop(ctx, task.ID, task.UpdatedAt, keys, nil, "", false, false, func(context.Context, string, string, string) bool { return false }, reject); err == nil {
		t.Fatal("ignored denial")
	}
	edit := codeEdit{Workspace: "w1", Path: "calc.go", Before: "a-b", After: "a+b"}
	target := filepath.Join(p.Folders[0].Path, "calc.go")
	for _, extra := range []codeEdit{
		{Workspace: "w2", Path: "calc.go", Before: "a-b", After: "a*b"},
		{Workspace: "w3", Path: "calc.go", Before: "a-b", After: "a*b"},
		{Workspace: "w1", Path: "../other.go", After: "package sample"},
	} {
		_, err := s.develop(ctx, task.ID, task.UpdatedAt, keys[:1], keys[1:], "", false, false, approveSample, func(_ context.Context, prompt string) (codePlan, error) {
			if !strings.Contains(prompt, `"ReadOnly":true`) || strings.Contains(prompt, p.Folders[0].Path) {
				t.Fatal("wrong context")
			}
			return codePlan{Edits: []codeEdit{edit, extra}}, nil
		})
		data, e := os.ReadFile(target)
		if err == nil || e != nil || !strings.Contains(string(data), "a-b") {
			t.Fatalf("partial write %v %v", err, e)
		}
	}
	_, err := s.develop(ctx, task.ID, task.UpdatedAt, keys[:1], nil, "", false, false, approveSample, func(_ context.Context, prompt string) (codePlan, error) {
		if strings.Contains(prompt, "product module") || strings.Contains(prompt, `"Name":"product"`) {
			t.Fatal("sent unselected module")
		}
		if e := os.WriteFile(target, []byte("manual change"), 0600); e != nil {
			t.Fatal(e)
		}
		return codePlan{Edits: []codeEdit{edit}}, nil
	})
	data, e := os.ReadFile(target)
	if err == nil || e != nil || string(data) != "manual change" {
		t.Fatal("overwrote manual edit")
	}
	_, err = s.develop(ctx, task.ID, task.UpdatedAt, keys, nil, "", false, false, approveSample, func(context.Context, string) (codePlan, error) {
		s.StopModel("workspace")
		return codePlan{Edits: []codeEdit{edit}}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "停止") {
		t.Fatalf("cancel %v", err)
	}
	_, err = s.develop(ctx, task.ID, task.UpdatedAt, keys, nil, "", false, false, func(context.Context, string, string, string) bool {
		p.Folders = p.Folders[:1]
		if _, e := s.SaveProject(ctx, p); e != nil {
			t.Fatal(e)
		}
		return true
	}, reject)
	if err == nil || !strings.Contains(err.Error(), "授权已变化") {
		t.Fatal("accepted revoked folder")
	}
}

func TestWorkspaceContextBudget(t *testing.T) {
	dir := t.TempDir()
	f := store.Folder{Name: "module", Path: dir}
	for name, body := range map[string]string{
		"a.go": strings.Repeat("a", 290000), "b.go": strings.Repeat("b", 290000),
		"target.go": strings.Repeat(">", 48000), "small.go": "package sample",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tree, err := openSources(t.Context(), f, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.root.Close()
	areas := []workArea{{folder: f, key: "w1", tree: tree}}
	prompt, err := codingPayload(store.ExecutionInput{}, "修复 target.go", "", areas)
	if err != nil || len(prompt) > contextBudget || areas[0].sent["target.go"] == "" || len(areas[0].sent) != 2 || len(tree.files) != 4 {
		t.Fatalf("selection %d %v", len(prompt), err)
	}
	for _, edit := range []codeEdit{{Workspace: "w1", Path: "a.go", After: "unseen"}, {Workspace: "w1", Path: "a.go", Before: tree.files["a.go"], After: "unseen"}} {
		if _, err = preparePlan(areas, codePlan{Edits: []codeEdit{edit}}, false); err == nil {
			t.Fatal("accepted edit to omitted file")
		}
	}
	areas[0].failed = true
	if _, err = preparePlan(areas, codePlan{Edits: []codeEdit{{Workspace: "w1", Path: "new_test.go", After: "package sample"}}}, true); err == nil {
		t.Fatal("changed tests in repair")
	}
}

func TestMultiDirectoryRunWithoutRepair(t *testing.T) {
	s, p, task, keys := sampleDevelopment(t)
	ctx := t.Context()
	for _, f := range p.Folders {
		if err := os.Rename(filepath.Join(f.Path, "calc_test.go"), filepath.Join(f.Path, "fixture.txt")); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	report, err := s.develop(ctx, task.ID, task.UpdatedAt, keys, nil, "", false, false, approveSample, func(context.Context, string) (codePlan, error) {
		calls++
		return codePlan{Edits: []codeEdit{
			{Workspace: "w1", Path: "calc.go", Before: "a-b", After: "a+b"},
			{Workspace: "w2", Path: "calc.go", Before: "a-b", After: "a*b"},
		}}, nil
	})
	if err != nil || calls != 1 || !strings.Contains(report, "0/2") {
		t.Fatalf("no-test result %q: %v", report, err)
	}
	for i, expected := range []string{"a+b", "a*b"} {
		data, err := os.ReadFile(filepath.Join(p.Folders[i].Path, "calc.go"))
		if err != nil || !strings.Contains(string(data), expected) {
			t.Fatalf("wrong workspace %v", err)
		}
	}
	review, err := s.TaskReview(ctx, task.ID)
	if err != nil || len(review.History) == 0 || !strings.Contains(review.History[0].Detail, report) {
		t.Fatalf("missing history: %v", err)
	}
}

func TestDevelopmentFailureReturnsRetryableError(t *testing.T) {
	s, _, task, keys := sampleDevelopment(t)
	report, err := s.develop(t.Context(), task.ID, task.UpdatedAt, keys[:1], nil, "", false, false, approveSample, func(context.Context, string) (codePlan, error) {
		return codePlan{Edits: []codeEdit{{Workspace: "w1", Path: "calc.go", Before: "a-b", After: "a*b"}}}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "自动测试未通过") || !strings.Contains(report, "0/1 个目录测试通过") {
		t.Fatalf("expected retryable test failure, report=%q err=%v", report, err)
	}
}

func TestHiddenWorkspaceFiles(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "hidden.go")
	if err := os.WriteFile(name, []byte("package private"), 0600); err != nil {
		t.Fatal(err)
	}
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	if err = windows.SetFileAttributes(ptr, windows.FILE_ATTRIBUTE_HIDDEN); err != nil {
		t.Fatal(err)
	}
	tree, err := openSources(t.Context(), store.Folder{Path: dir}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.root.Close()
	if len(tree.files) != 0 {
		t.Fatal("read hidden file")
	}
	if _, err = tree.prepare([]codeEdit{{Path: "hidden.go", After: "package changed"}}); err == nil {
		t.Fatal("accepted hidden target")
	}
}

func TestWindowsLineEndings(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "calc.go"), []byte("package sum\r\nvar x=1\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	tree, err := openSources(t.Context(), store.Folder{Path: dir}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.root.Close()
	changes, err := tree.prepare([]codeEdit{{Path: "calc.go", Before: "package sum\nvar x=1", After: "package sum\nvar x=2"}})
	if err != nil || changes["calc.go"] != "package sum\r\nvar x=2\r\n" {
		t.Fatalf("CRLF not preserved: %q %v", changes, err)
	}
}

func TestTestOnlyOffline(t *testing.T) {
	s, p, task, keys := sampleDevelopment(t)
	dir := p.Folders[0].Path
	front := t.TempDir()
	if err := os.WriteFile(filepath.Join(front, "App.vue"), []byte("<template/>"), 0600); err != nil {
		t.Fatal(err)
	}
	p.Folders[1].Path = front
	if _, err := s.SaveProject(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	keys[1] = p.Folders[1].ID + ":2"
	if err := os.Rename(filepath.Join(dir, "calc_test.go"), filepath.Join(dir, "calc_test.txt")); err != nil {
		t.Fatal(err)
	}
	report, err := s.develop(t.Context(), task.ID, task.UpdatedAt, nil, keys, "", true, true, approveSample, func(context.Context, string) (codePlan, error) {
		t.Fatal("test-only called model")
		return codePlan{}, nil
	})
	if err != nil || !strings.Contains(report, "未找到 Go 测试") || !strings.Contains(report, "Vue") || !strings.Contains(report, "0/2") {
		t.Fatalf("%s %v", report, err)
	}
}
