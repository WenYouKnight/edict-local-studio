package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectFolderRole(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		files      map[string]string
	}{
		{"vue", "前端", map[string]string{"src/App.vue": ""}},
		{"react", "前端", map[string]string{"package.json": `{"dependencies":{"react-dom":"18"}}`}},
		{"node", "后端", map[string]string{"package.json": `{"dependencies":{"@nestjs/core":"10"},"devDependencies":{"typescript":"5"}}`}},
		{"mixed", "全栈", map[string]string{"api/go.mod": "", "web/src/index.tsx": ""}},
		{"java", "后端", map[string]string{"pom.xml": "", "node_modules/ui/index.vue": "", "dist/index.html": "", "vendor/view.jsx": ""}},
		{"unknown", "", map[string]string{"package.json": "{}", "index.ts": "", "README.md": ""}},
		{"malformed", "", map[string]string{"package.json": "{"}},
		{"docs", "后端", map[string]string{"go.mod": "", "docs/index.html": "", "coverage/index.html": "", "examples/ui/App.vue": "", "fixtures/server.ts": ""}},
		{"mock", "前端", map[string]string{"package.json": `{"dependencies":{"react":"18"},"devDependencies":{"express":"4"}}`}},
		{"static", "前端", map[string]string{"index.html": ""}},
		{"api docs", "后端", map[string]string{"api/go.mod": "", "swagger/index.html": ""}},
		{"empty", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for file, body := range tc.files {
				p := filepath.Join(dir, file)
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if role, hint := detectFolderRole(t.Context(), dir); role != tc.role || hint == "" {
				t.Fatalf("got %q (%s), want %q", role, hint, tc.role)
			}
		})
	}
}
