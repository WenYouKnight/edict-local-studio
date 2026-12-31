package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"github.com/google/uuid"
)

type sourceTree struct {
	root          *os.Root
	base          string
	dirs          map[string]bool
	files         map[string]string
	stack         map[string]bool
	stackEvidence map[string][]string
	nestedModule  bool
}

var deviceName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|com[0-9¹²³]|lpt[0-9¹²³]) *(\.|$)`)

func sourceName(name string) bool {
	if !fs.ValidPath(name) || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:~") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if deviceName.MatchString(part) || strings.HasPrefix(part, ".") || strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") {
			return false
		}
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".go", ".py", ".js", ".jsx", ".ts", ".tsx", ".vue", ".css", ".html", ".java", ".rs", ".cs", ".cpp", ".h", ".c", ".kt", ".swift", ".dart", ".php", ".rb", ".svelte", ".mjs", ".scss":
		return true
	}
	return false
}

func openSources(ctx context.Context, folder store.Folder, all []store.Folder, goOnly bool) (*sourceTree, error) {
	return scanWorkspace(ctx, folder, all, goOnly, nil)
}

// A classification pass inspects names and selected manifests without loading source bodies.
func scanWorkspace(ctx context.Context, folder store.Folder, all []store.Folder, goOnly bool, role *folderSignals) (*sourceTree, error) {
	dir := filepath.Clean(folder.Path)
	if !filepath.IsAbs(dir) || len(filepath.VolumeName(dir)) != 2 || filepath.Dir(dir) == dir {
		return nil, errors.New("只支持本地项目子目录")
	}
	for p := dir; filepath.Dir(p) != p; p = filepath.Dir(p) {
		st, err := os.Lstat(p)
		if err != nil || !st.IsDir() || st.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || (p == dir && hiddenOrLinked(st)) {
			return nil, errors.New("目录不可用或包含链接")
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	tree := &sourceTree{root: root, dirs: map[string]bool{}, files: map[string]string{}, stack: map[string]bool{}, stackEvidence: map[string][]string{}}
	handle, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	tree.base = workspacePath(handle)
	selected, openErr := os.Open(dir)
	sameDirectory := openErr == nil && workspaceDirectory(handle, selected)
	if selected != nil {
		selected.Close()
	}
	handle.Close()
	if tree.base == "" || !sameDirectory {
		root.Close()
		return nil, errors.New("无法确认工作区位置")
	}
	count, total := 0, 0
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		count++
		if count > 50000 {
			return errors.New("文件太多，请选择更小的目录")
		}
		if name != "." && (strings.HasPrefix(d.Name(), ".") || d.Type()&(os.ModeSymlink|os.ModeIrregular) != 0) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if name != "." {
			info, err := d.Info()
			if err != nil {
				return err
			}
			if hiddenOrLinked(info) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
		}
		if d.IsDir() {
			if role != nil && name != "." {
				switch strings.ToLower(d.Name()) {
				case "coverage", "storybook-static", "__tests__", "testdata", "fixtures", "__fixtures__", "docs", "examples", "__mocks__", "venv", "site-packages":
					return fs.SkipDir
				}
			}
			switch strings.ToLower(d.Name()) {
			case "node_modules", "vendor", "dist", "build", "bin", "out", "target", "__pycache__":
				return fs.SkipDir
			}
			for _, other := range all {
				if name != "." && strings.EqualFold(filepath.Join(dir, name), other.Path) {
					return fs.SkipDir
				}
			}
			tree.dirs[name] = true
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if role != nil {
			role.inspect(tree, name)
			if role.front != "" && role.back != "" {
				return fs.SkipAll
			}
			return nil
		}
		if d.Name() == "go.mod" && name != "go.mod" {
			tree.nestedModule = true
		}
		tree.detectStack(name)
		if name != "go.mod" && (!sourceName(name) || goOnly && !strings.HasSuffix(name, ".go")) {
			return nil
		}
		data, err := tree.read(name)
		if err != nil {
			return fmt.Errorf("无法安全读取 %s：%w", name, err)
		}
		total += len(data)
		if total > 32<<20 {
			return errors.New("源码超过 32 MiB，请选择较小目录")
		}
		tree.files[name] = data
		return nil
	})
	if err != nil {
		root.Close()
		return nil, err
	}
	return tree, nil
}

func (t *sourceTree) read(name string) (string, error) {
	f, err := t.root.Open(filepath.FromSlash(name))
	if err != nil {
		return "", err
	}
	defer f.Close()
	if !workspaceFile(f, filepath.Join(t.base, name)) {
		return "", errors.New("拒绝链接或路径别名")
	}
	data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(data) > 1<<20 || !utf8.Valid(data) {
		return "", errors.New("仅支持不超过 1 MiB 的 UTF-8 源码")
	}
	return string(data), nil
}

func hiddenOrLinked(info fs.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || data.FileAttributes&(syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_REPARSE_POINT) != 0
}

type codeEdit struct{ Workspace, Path, Before, After string }

func (t *sourceTree) prepare(edits []codeEdit) (map[string]string, error) {
	if len(edits) > 40 {
		return nil, errors.New("单次修改超过 40 项")
	}
	changes := map[string]string{}
	seen := map[string]string{}
	for _, e := range edits {
		name := e.Path
		lower := strings.ToLower(name)
		if !sourceName(name) || !t.dirs[path.Dir(name)] || seen[lower] != "" && seen[lower] != name || strings.ContainsRune(e.After, 0) {
			return nil, fmt.Errorf("拒绝工作区外、别名或非源码路径 %q", name)
		}
		seen[lower] = name
		old, exists := t.files[name]
		if exists {
			current, err := t.read(name)
			if err != nil || current != old {
				return nil, fmt.Errorf("%s 已变化，停止写入", name)
			}
		} else if _, err := t.root.Lstat(filepath.FromSlash(name)); !errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("拒绝覆盖未读取文件 %s", name)
		}
		if prev, ok := changes[name]; ok {
			old = prev
			exists = true
		}
		if exists {
			// Models often return LF even when the Windows checkout uses CRLF.
			if strings.Contains(old, "\r\n") && !strings.Contains(strings.ReplaceAll(old, "\r\n", ""), "\n") {
				e.Before = strings.ReplaceAll(strings.ReplaceAll(e.Before, "\r\n", "\n"), "\n", "\r\n")
				e.After = strings.ReplaceAll(strings.ReplaceAll(e.After, "\r\n", "\n"), "\n", "\r\n")
			}
			if e.Before == "" || strings.Count(old, e.Before) != 1 {
				return nil, fmt.Errorf("%s 的替换位置不唯一，请重试", name)
			}
			old = strings.Replace(old, e.Before, e.After, 1)
		} else {
			if e.Before != "" {
				return nil, errors.New("找不到待修改的源码")
			}
			old = e.After
		}
		if strings.TrimSpace(old) == "" || len(old) > 1<<20 {
			return nil, errors.New("拒绝清空或写入过大的源码")
		}
		changes[name] = old
	}
	return changes, nil
}

func (t *sourceTree) write(name, body string) error {
	if !sourceName(name) || !t.dirs[path.Dir(name)] {
		return errors.New("未授权路径")
	}
	rel := filepath.FromSlash(name)
	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		info, err := t.root.Lstat(dir)
		if err != nil || !info.IsDir() || hiddenOrLinked(info) {
			return errors.New("目标目录已变化")
		}
	}
	old, exists := t.files[name]
	if !exists {
		f, err := t.root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		if !workspaceFile(f, filepath.Join(t.base, rel)) {
			f.Close()
			return errors.New("路径已变更")
		}
		_, err = f.WriteString(body)
		return errors.Join(err, f.Close())
	}
	current, err := t.read(name)
	if err != nil || current != old {
		return errors.New("源码已变化，请重试")
	}
	return t.replace(rel, body)
}

func (t *sourceTree) replace(rel, body string) error {
	tmp := filepath.Join(filepath.Dir(rel), ".edict-"+uuid.NewString())
	f, err := t.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer t.root.Remove(tmp)
	if !workspaceFile(f, filepath.Join(t.base, tmp)) {
		f.Close()
		return errors.New("目录已变化")
	}
	_, err = f.WriteString(body)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return t.root.Rename(tmp, rel)
}
