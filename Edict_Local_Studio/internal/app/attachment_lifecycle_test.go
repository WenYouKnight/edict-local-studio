package app

import (
	"context"
	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"os"
	"path/filepath"
	"testing"
)

func TestAttachmentRestartAndCopy(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.SaveProject(ctx, store.Project{Name: "原项目"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.SaveAttachment(ctx, p.ID, "demo.txt", "text/plain", "YWJj", "abc")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = NewService(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	items, err := s.ListAttachments(ctx, p.ID)
	if err != nil || len(items) != 1 || items[0].ID != a.ID {
		t.Fatal("重开后附件丢失", err)
	}
	raw, err := s.store.Backup(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.store.Restore(ctx, raw, "副本"); err != nil {
		t.Fatal(err)
	}
	projects, err := s.ListProjects(ctx)
	if err != nil || len(projects) != 2 {
		t.Fatal(err)
	}
	for _, project := range projects {
		if project.ID == p.ID {
			continue
		}
		copyItems, err := s.ListAttachments(ctx, project.ID)
		if err != nil || len(copyItems) != 1 {
			t.Fatal(err)
		}
		clone := copyItems[0]
		if clone.StoragePath == a.StoragePath {
			t.Fatal("副本共享原件")
		}
		if err = s.DeleteAttachment(ctx, project.ID, clone.ID); err != nil {
			t.Fatal(err)
		}
		if _, err = os.Stat(clone.StoragePath); !os.IsNotExist(err) {
			t.Fatal("副本文件未删除")
		}
	}
	raw, err = s.store.Backup(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	dest, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	if err = dest.store.Restore(ctx, raw, ""); err != nil {
		t.Fatal(err)
	}
	restored, err := dest.ListAttachments(ctx, p.ID)
	if err != nil || len(restored) != 1 || filepath.Dir(restored[0].StoragePath) != filepath.Join(dest.dataDir, "attachments", p.ID) {
		t.Fatal("恢复目录错误", err)
	}
	for _, path := range []string{a.StoragePath, restored[0].StoragePath} {
		if b, e := os.ReadFile(path); e != nil || string(b) != "abc" {
			t.Fatal("原件内容错误", e)
		}
	}
}
