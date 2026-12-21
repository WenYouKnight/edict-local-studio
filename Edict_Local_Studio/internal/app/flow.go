package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type FlowStep struct {
	Label     string `json:"label"`
	Evidence  string `json:"evidence"`
	Parent    int    `json:"parent"`
	Condition string `json:"condition"`
}

type FlowResult struct {
	Steps    []FlowStep `json:"steps"`
	Warnings []string   `json:"warnings"`
}

func (r *FlowResult) warn(message string) {
	for _, w := range r.Warnings {
		if w == message {
			return
		}
	}
	if len(r.Warnings) < 20 {
		r.Warnings = append(r.Warnings, message)
	}
}

func (s *Service) flowProject(ctx context.Context, id string) (store.Project, error) {
	projects, err := s.store.ListProjects(ctx)
	if err != nil {
		return store.Project{}, err
	}
	for _, p := range projects {
		if p.ID == id {
			return p, nil
		}
	}
	return store.Project{}, errors.New("请重新选择有效项目")
}

// AnalyzeFlow reads only the selected, individually approved folder revisions.
func (s *Service) AnalyzeFlow(ctx context.Context, projectID, entry string, selected []string, exclusions []string) (FlowResult, error) {
	return s.analyzeFlow(ctx, projectID, entry, selected, exclusions, func(message string) bool {
		allow := false
		d := application.Get().Dialog.Question().SetTitle("业务流程图 · 单次只读授权").SetMessage(message)
		d.AddButton("允许一次").OnClick(func() { allow = true })
		d.AddButton("拒绝").SetAsDefault().SetAsCancel()
		d.Show()
		return allow
	})
}

func (s *Service) analyzeFlow(ctx context.Context, projectID, entry string, selected []string, exclusions []string, ask func(string) bool) (FlowResult, error) {
	r := FlowResult{Steps: []FlowStep{}, Warnings: []string{}}
	p, err := s.flowProject(ctx, projectID)
	if err != nil {
		return r, err
	}
	entry = strings.TrimSpace(entry)
	if !token.IsIdentifier(entry) || len(selected) == 0 {
		return r, errors.New("请选择目录并填写入口函数名")
	}
	skip := map[string]bool{"node_modules": true, "vendor": true, "dist": true, "build": true, "bin": true, "out": true, "target": true}
	for _, x := range exclusions {
		if x = strings.TrimSpace(x); x != "" {
			skip[strings.ToLower(x)] = true
		}
	}
	var approved []store.Folder
	var scope []string
	for _, key := range selected {
		var f store.Folder
		for _, folder := range p.Folders {
			if fmt.Sprintf("%s:%d", folder.ID, folder.Revision) == key {
				f = folder
				break
			}
		}
		if f.ID == "" {
			return r, errors.New("目录已变更，请刷新项目")
		}
		allow := ask(fmt.Sprintf("是否允许本次本地分析？\n项目：%s\n目录：%s\n入口：%s\n读取目录清单、Go、go.mod、Vue、JS 和 TS。跳过隐藏项、依赖、构建目录及排除项：%s。不会执行代码或联网。本地保留授权决定与流程位置摘要。", p.Name, f.Path, entry, strings.Join(exclusions, "、")))
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		scope = append(scope, fmt.Sprintf("%s（%s · 修订 %d）%s", f.Name, f.Path, f.Revision, map[bool]string{true: "允许一次", false: "拒绝"}[allow]))
		if allow {
			approved = append(approved, f)
		} else {
			r.warn(f.Name + "：未授权")
		}
	}
	a := analysis{result: &r, files: token.NewFileSet(), functions: map[string][]function{}, entry: entry}
	for _, f := range approved {
		current, err := s.flowProject(ctx, projectID)
		if err != nil || !slices.Equal(current.Folders, p.Folders) {
			return FlowResult{}, errors.New("授权期间目录已变更，请重新选择")
		}
		a.scan(ctx, f, p.Folders, skip)
	}
	if ctx.Err() != nil {
		return FlowResult{}, ctx.Err()
	}
	current, err := s.flowProject(ctx, projectID)
	if err != nil {
		return FlowResult{}, err
	}
	if !slices.Equal(current.Folders, p.Folders) {
		return FlowResult{}, errors.New("目录已变更，请重新分析")
	}
	matches := a.functions[entry]
	if len(matches)+len(a.clients) > 1 {
		r.warn("入口不唯一，请缩小范围或排除同名文件")
	} else if len(a.clients) == 1 {
		a.traceClient(a.clients[0])
	} else if len(matches) == 1 {
		fn := matches[0]
		r.Steps = append(r.Steps, FlowStep{Label: entry, Evidence: a.location(fn, fn.decl), Parent: -1})
		a.walk(fn, fn.decl.Body.List, 0, "", 0)
	} else {
		r.warn("无法判断：未找到入口。请核对函数名、授权与语言，未切换为需求图。")
	}
	summary := FlowResult{Steps: slices.Clone(r.Steps), Warnings: r.Warnings}
	for i, n := range summary.Steps {
		label := "操作"
		for _, kind := range []string{"判断", "匹配", "其他情况", "返回", "调用", "待核实", "发起请求", "候选路由"} {
			if strings.HasPrefix(n.Label, kind) {
				label = kind
				break
			}
		}
		summary.Steps[i].Label = label
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return r, err
	}
	if err = s.store.SaveFlow(ctx, store.FlowHistory{ProjectID: projectID, Entry: entry, Scope: strings.Join(scope, "\n"), Summary: string(data), CreatedAt: time.Now().Format(time.RFC3339)}); err != nil {
		return FlowResult{}, err
	}
	return r, nil
}

func (s *Service) ListFlowHistory(ctx context.Context, projectID string) ([]store.FlowHistory, error) {
	return s.store.ListFlowHistory(ctx, projectID)
}

type function struct {
	decl           *ast.FuncDecl
	file           *ast.File
	path, dir, pkg string
	src            []byte
}
type analysis struct {
	entry          string
	clients        []clientEntry
	routes         []route
	result         *FlowResult
	files          *token.FileSet
	functions      map[string][]function
	bytes, entries int
}

func (a *analysis) scan(ctx context.Context, f store.Folder, all []store.Folder, skip map[string]bool) {
	warn := func(msg string) { a.result.warn(f.Name + "：" + msg) }
	for dir := filepath.Clean(f.Path); ; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			warn("路径失效或包含链接，请重新定位")
			return
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	root, err := os.OpenRoot(f.Path)
	if err != nil {
		warn("无法打开，请核对权限")
		return
	}
	defer root.Close()
	dir, err := root.Open(".")
	if err != nil {
		warn("无法核对目录位置")
		return
	}
	base := workspacePath(dir)
	dir.Close()
	if base == "" {
		warn("无法核对目录位置")
		return
	}
	modules := map[string]string{}
	err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		a.entries++
		if a.entries > 50000 || a.bytes > 32<<20 {
			warn("达到扫描上限，请缩小范围")
			return fs.SkipAll
		}
		if err != nil {
			warn("部分路径不可读")
			return nil
		}
		name := strings.ToLower(d.Name())
		if path != "." && (strings.HasPrefix(name, ".") || skip[name] || d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		abs := filepath.Join(f.Path, path)
		if d.IsDir() {
			if path != "." {
				for _, other := range all {
					if strings.EqualFold(abs, other.Path) {
						return fs.SkipDir
					}
				}
			}
			return nil
		}
		if !d.Type().IsRegular() || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		ext := filepath.Ext(name)
		client := ext == ".ts" || ext == ".js" || ext == ".vue" || ext == ".tsx" || ext == ".jsx"
		if strings.HasSuffix(name, ".d.ts") || strings.HasSuffix(name, ".min.js") {
			return nil
		}
		if !client && name != "go.mod" && !strings.HasSuffix(name, ".go") {
			switch filepath.Ext(name) {
			case ".py", ".java", ".cs", ".rs", ".php", ".kt", ".swift", ".cpp", ".rb":
				warn("存在暂不支持的语言，相关文件未解析")
			}
			return nil
		}
		file, e := root.Open(filepath.FromSlash(path))
		if e != nil {
			warn("部分文件不可读")
			return nil
		}
		defer file.Close()
		if !workspaceFile(file, filepath.Join(base, path)) {
			warn("已跳过多硬链接或无法确认位置的文件")
			return nil
		}
		src, e := io.ReadAll(io.LimitReader(file, (1<<20)+1))
		a.bytes += len(src)
		if e != nil || len(src) > 1<<20 {
			warn("部分文件读取失败或超过 1 MiB")
			return nil
		}
		if client {
			a.readClient(abs, src, ext)
			return nil
		}
		if name == "go.mod" {
			for _, line := range strings.Split(string(src), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 && fields[0] == "module" {
					modules[filepath.Dir(abs)] = strings.Trim(fields[1], "\"")
					break
				}
			}
			return nil
		}
		parsed, e := parser.ParseFile(a.files, path, src, parser.ParseComments)
		if e != nil {
			warn("部分 Go 文件无法解析")
			return nil
		}
		for _, decl := range parsed.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				key := fn.Name.Name
				item := function{fn, parsed, abs, filepath.Dir(abs), "", src}
				a.functions[key] = append(a.functions[key], item)
				a.readRoutes(item)
			}
		}
		return nil
	})
	if err != nil {
		warn("扫描中断")
	}
	for _, list := range a.functions {
		for i, fn := range list {
			if fn.pkg != "" {
				continue
			}
			for dir := fn.dir; ; dir = filepath.Dir(dir) {
				if mod, ok := modules[dir]; ok {
					rel, _ := filepath.Rel(dir, fn.dir)
					list[i].pkg = mod
					if rel != "." {
						list[i].pkg += "/" + filepath.ToSlash(rel)
					}
					break
				}
				if filepath.Dir(dir) == dir {
					break
				}
			}
		}
	}
}
