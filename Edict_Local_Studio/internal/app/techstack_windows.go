package app

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

// TechStackSummary describes the technology detected from one authorized folder.
// It is advisory and never grants permission to execute a command.
type TechStackSummary struct {
	FolderID          string
	Revision          int
	Name              string
	Stack             []string
	Evidence          []string
	AutomaticTest     string
	SuggestedCommands []string
}

func (t *sourceTree) detectStack(name string) {
	lower := strings.ToLower(name)
	base := strings.ToLower(path.Base(name))
	add := func(stack, evidence string) {
		t.stack[stack] = true
		if len(t.stackEvidence[stack]) >= 8 {
			return
		}
		for _, item := range t.stackEvidence[stack] {
			if item == evidence {
				return
			}
		}
		t.stackEvidence[stack] = append(t.stackEvidence[stack], evidence)
	}
	switch {
	case base == "go.mod" || strings.HasSuffix(lower, ".go"):
		add("Go", name)
	case base == "package.json" || base == "tsconfig.json" || strings.HasSuffix(lower, ".vue") || strings.HasSuffix(lower, ".js") || strings.HasSuffix(lower, ".jsx") || strings.HasSuffix(lower, ".ts") || strings.HasSuffix(lower, ".tsx") || strings.HasSuffix(lower, ".mjs"):
		add("Vue / TypeScript / JavaScript", name)
	case base == "pyproject.toml" || base == "requirements.txt" || base == "setup.py" || strings.HasSuffix(lower, ".py"):
		add("Python", name)
	case base == "pom.xml" || base == "build.gradle" || base == "build.gradle.kts" || strings.HasSuffix(lower, ".java") || strings.HasSuffix(lower, ".kt"):
		add("Java / Kotlin", name)
	case base == "cargo.toml" || strings.HasSuffix(lower, ".rs"):
		add("Rust", name)
	case strings.HasSuffix(lower, ".csproj") || strings.HasSuffix(lower, ".sln") || strings.HasSuffix(lower, ".cs"):
		add("C# / .NET", name)
	}
}

func techStackSummary(tree *sourceTree, folder store.Folder) TechStackSummary {
	stack := mapsKeys(tree.stack)
	sort.Strings(stack)
	if len(stack) == 0 {
		stack = []string{"未知或混合"}
	}
	evidence := []string{}
	for _, item := range stack {
		evidence = append(evidence, tree.stackEvidence[item]...)
	}
	sort.Strings(evidence)
	automatic := "不可自动执行，建议手动验证"
	commands := []string{}
	if tree.stack["Go"] && len(stack) == 1 && tree.files["go.mod"] != "" && !tree.nestedModule {
		automatic = "支持 Go WASI 离线测试（仅包含测试文件时执行）"
		commands = []string{"go test ./..."}
	} else if tree.stack["Go"] && tree.files["go.mod"] != "" {
		automatic = "仅自动验证 Go WASI，其他技术栈需手动验证"
		commands = append(commands, "go test ./...")
	}
	for _, item := range stack {
		switch item {
		case "Vue / TypeScript / JavaScript":
			commands = append(commands, "npm test 或 npm run build（手动确认）")
		case "Python":
			commands = append(commands, "pytest（手动确认）")
		case "Java / Kotlin":
			commands = append(commands, "mvn test 或 ./gradlew test（手动确认）")
		case "Rust":
			commands = append(commands, "cargo test（手动确认）")
		case "C# / .NET":
			commands = append(commands, "dotnet test（手动确认）")
		}
	}
	return TechStackSummary{FolderID: folder.ID, Revision: folder.Revision, Name: folder.Name, Stack: stack, Evidence: evidence, AutomaticTest: automatic, SuggestedCommands: commands}
}

func mapsKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

// WorkspaceTechStack inspects one approved folder without sending source or running commands.
func (s *Service) WorkspaceTechStack(ctx context.Context, projectID, folderID string, revision int) (TechStackSummary, error) {
	items, err := s.WorkspaceTechStacks(ctx, projectID, []string{fmt.Sprintf("%s:%d", folderID, revision)})
	if err != nil {
		return TechStackSummary{}, err
	}
	return items[0], nil
}

// WorkspaceTechStacks scans explicitly selected folders after one local consent prompt.
func (s *Service) WorkspaceTechStacks(ctx context.Context, projectID string, selections []string) ([]TechStackSummary, error) {
	if len(selections) == 0 {
		return nil, errors.New("请选择要识别的目录")
	}
	p, err := s.flowProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	available := map[string]store.Folder{}
	for _, folder := range p.Folders {
		available[fmt.Sprintf("%s:%d", folder.ID, folder.Revision)] = folder
	}
	folders := make([]store.Folder, 0, len(selections))
	seen := map[string]bool{}
	for _, key := range selections {
		folder, ok := available[key]
		if !ok || seen[key] {
			return nil, errors.New("目录已变更或重复，请重新选择")
		}
		seen[key] = true
		folders = append(folders, folder)
	}
	scope := ""
	for _, folder := range folders {
		scope += fmt.Sprintf("\n%s · %s · %s（修订 %d）", folder.Name, folder.Role, folder.Path, folder.Revision)
	}
	if !s.consent(ctx, "识别目录技术栈 · 仅本次", scope, "只读取所选目录中的文件名和受限源码快照，用于判断技术栈和测试方式。不发送到外部服务，不修改文件，不执行项目命令。") {
		return nil, errors.New("已取消")
	}
	result := make([]TechStackSummary, 0, len(folders))
	for _, folder := range folders {
		tree, err := openSources(ctx, folder, p.Folders, false)
		if err != nil {
			return nil, fmt.Errorf("%s：%w", folder.Name, err)
		}
		summary := techStackSummary(tree, folder)
		tree.root.Close()
		result = append(result, summary)
	}
	current, err := s.flowProject(ctx, projectID)
	if err != nil || !slices.Equal(current.Folders, p.Folders) {
		return nil, errors.New("目录授权已变化，请重新选择")
	}
	return result, nil
}
