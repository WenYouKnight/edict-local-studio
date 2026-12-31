package app

import (
	"context"
	"encoding/json"
	"path"
	"strings"
	"time"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// ChooseProjectFolder returns the selected path, suggested role and local detection hint.
// The native picker limits the one-time inspection to a user-selected folder.
func (s *Service) ChooseProjectFolder(ctx context.Context) ([]string, error) {
	dir, err := application.Get().Dialog.OpenFile().SetTitle("选择项目目录并在本机识别用途（仅查看文件名和 package.json）").CanChooseFiles(false).CanChooseDirectories(true).PromptForSingleSelection()
	if err != nil || dir == "" {
		return []string{}, err
	}
	role, hint := detectFolderRole(ctx, dir)
	return []string{dir, role, hint}, nil
}

type folderSignals struct {
	front, back, static string
	manifests           int
	incomplete          bool
}

func detectFolderRole(ctx context.Context, dir string) (string, string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var signals folderSignals
	tree, err := scanWorkspace(ctx, store.Folder{Path: dir}, nil, false, &signals)
	if err != nil {
		return "", "目录无法完整识别，请手动填写用途"
	}
	tree.root.Close()
	switch {
	case signals.front != "" && signals.back != "":
		return "全栈", signals.front + " · " + signals.back
	case signals.incomplete:
		return "", "依赖清单无法完整识别，请手动填写用途"
	case signals.front != "":
		return "前端", signals.front
	case signals.back != "":
		return "后端", signals.back
	case signals.static != "":
		return "前端", signals.static
	default:
		return "", "未找到明确的项目特征，可手动填写用途"
	}
}

func (f *folderSignals) inspect(tree *sourceTree, name string) {
	base := strings.ToLower(path.Base(name))
	switch {
	case base == "package.json":
		f.manifests++
		if f.manifests > 64 {
			f.incomplete = true
			return
		}
		body, err := tree.read(name)
		var pkg struct{ Dependencies, DevDependencies map[string]string }
		if err != nil || json.Unmarshal([]byte(strings.TrimPrefix(body, "\ufeff")), &pkg) != nil {
			f.incomplete = true
			return
		}
		for i, deps := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
			for _, dep := range []string{"vue", "react", "react-dom", "@angular/core", "svelte", "next", "nuxt", "solid-js", "preact"} {
				if _, ok := deps[dep]; ok && f.front == "" {
					f.front = dep
				}
			}
			if i == 1 {
				continue
			}
			for _, dep := range []string{"express", "koa", "fastify", "@nestjs/core", "hapi", "@hapi/hapi", "egg", "hono"} {
				if _, ok := deps[dep]; ok && f.back == "" {
					f.back = dep
				}
			}
		}
	case base == "index.html":
		f.static = base
	case base == "angular.json" || strings.HasPrefix(base, "vue.config.") || strings.HasPrefix(base, "next.config.") || strings.HasPrefix(base, "nuxt.config.") || strings.HasPrefix(base, "vite.config.") || strings.HasPrefix(base, "svelte.config."):
		if f.front == "" {
			f.front = name
		}
	case base == "go.mod" || base == "pom.xml" || base == "manage.py" || base == "artisan" || base == "nest-cli.json" || base == "server.js" || base == "server.ts" || base == "wsgi.py" || base == "asgi.py" || base == "build.gradle" || base == "build.gradle.kts" || base == "program.cs" || base == "main.go" || base == "app.py" || base == "main.py" || base == "main.rs":
		if f.back == "" {
			f.back = name
		}
	default:
		switch path.Ext(base) {
		case ".vue", ".svelte", ".jsx", ".tsx", ".astro":
			if f.front == "" {
				f.front = base
			}
		}
	}
}
