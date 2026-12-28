package app

import (
	"testing"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

func TestDetectStackRecognizesCommonTechnologies(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"go.mod", "Go"},
		{"cmd/main.go", "Go"},
		{"src/App.vue", "Vue / TypeScript / JavaScript"},
		{"package.json", "Vue / TypeScript / JavaScript"},
		{"pyproject.toml", "Python"},
		{"src/main.py", "Python"},
		{"pom.xml", "Java / Kotlin"},
		{"src/Main.kt", "Java / Kotlin"},
		{"Cargo.toml", "Rust"},
		{"app.csproj", "C# / .NET"},
	}
	for _, tc := range cases {
		tree := &sourceTree{stack: map[string]bool{}, stackEvidence: map[string][]string{}}
		tree.detectStack(tc.name)
		if !tree.stack[tc.want] {
			t.Fatalf("%s: missing %s in %#v", tc.name, tc.want, tree.stack)
		}
	}
}

func TestTechStackSummaryProvidesHonestTestingGuidance(t *testing.T) {
	tree := &sourceTree{files: map[string]string{"go.mod": "module example"}, stack: map[string]bool{"Go": true, "Python": true}, stackEvidence: map[string][]string{"Go": {"go.mod"}, "Python": {"main.py"}}}
	summary := techStackSummary(tree, store.Folder{ID: "f1", Revision: 3, Name: "服务"})
	if summary.AutomaticTest != "仅自动验证 Go WASI，其他技术栈需手动验证" {
		t.Fatalf("unexpected automatic test guidance: %q", summary.AutomaticTest)
	}
	if len(summary.SuggestedCommands) != 2 {
		t.Fatalf("unexpected command guidance: %#v", summary.SuggestedCommands)
	}
}

func TestTechStackSummaryForEmptyFolder(t *testing.T) {
	summary := techStackSummary(&sourceTree{stack: map[string]bool{}, stackEvidence: map[string][]string{}}, store.Folder{})
	if len(summary.Stack) != 1 || summary.Stack[0] != "未知或混合" {
		t.Fatalf("unexpected stack: %#v", summary.Stack)
	}
	if summary.AutomaticTest == "" {
		t.Fatal("missing test guidance")
	}
}
