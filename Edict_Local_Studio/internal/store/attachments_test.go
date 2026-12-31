package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAttachmentsAreProjectScopedAndIncludedInBackup(t *testing.T) {
	ctx := context.Background()
	source := testStore(t)
	p, err := source.SaveProject(ctx, Project{Name: "附件源项目"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := source.SaveProject(ctx, Project{Name: "附件其他项目"})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(source.dir, "attachments", p.ID)
	check(t, os.MkdirAll(dir, 0700))
	original := filepath.Join(dir, "sample.bin")
	check(t, os.WriteFile(original, []byte("正文内容"), 0600))
	want, err := source.SaveAttachment(ctx, p.ID, "目标说明.txt", "text/plain", original, "正文内容", 12)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = source.SaveAttachment(ctx, other.ID, "其他.txt", "text/plain", "attachments/other/1", "其他正文", 9); err != nil {
		t.Fatal(err)
	}
	got, err := source.ListAttachments(ctx, p.ID)
	if err != nil || len(got) != 1 || got[0].ID != want.ID {
		t.Fatalf("project attachment list = %#v, error %v", got, err)
	}
	if _, err = source.SaveAttachment(ctx, " ", "x", "text/plain", "path", "", 1); err == nil {
		t.Fatal("empty project ID should be rejected")
	}

	backup, err := source.Backup(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	restored := testStore(t)
	if err = restored.Restore(ctx, backup, "附件恢复项目"); err != nil {
		t.Fatal(err)
	}
	projects, err := restored.ListProjects(ctx)
	if err != nil || len(projects) != 1 {
		t.Fatalf("restored projects = %d, error %v", len(projects), err)
	}
	cloned, err := restored.ListAttachments(ctx, projects[0].ID)
	if err != nil || len(cloned) != 1 {
		t.Fatalf("restored attachments = %#v, error %v", cloned, err)
	}
	content, err := os.ReadFile(cloned[0].StoragePath)
	check(t, err)
	if !bytes.Equal(content, []byte("正文内容")) {
		t.Fatal("附件原件恢复失败")
	}
	if cloned[0].Name != want.Name || cloned[0].ExtractedText != want.ExtractedText || cloned[0].StoragePath == want.StoragePath || filepath.Dir(cloned[0].StoragePath) != filepath.Join(restored.dir, "attachments", projects[0].ID) {
		t.Fatalf("restored attachment = %#v, want metadata from %#v", cloned[0], want)
	}
}

func TestLegacyAttachmentKeepsTextWithoutUsingOldPath(t *testing.T) {
	ctx := context.Background()
	source := testStore(t)
	p, err := source.SaveProject(ctx, Project{Name: "历史项目"})
	check(t, err)
	path, err := source.WriteAttachmentFile(p.ID, []byte("hello"))
	check(t, err)
	_, err = source.SaveAttachment(ctx, p.ID, "note.txt", "text/plain", path, "hello", 5)
	check(t, err)
	raw, err := source.Backup(ctx, "")
	check(t, err)
	var box envelope
	var data snapshot
	check(t, json.Unmarshal(raw, &box))
	check(t, json.Unmarshal(box.Data, &data))
	data.Version = 1
	data.Files = nil
	table := data.Tables["attachments"]
	for i, col := range table.Columns {
		if col == "storage_path" {
			table.Rows[0][i] = path
		}
	}
	body, err := json.Marshal(data)
	check(t, err)
	raw, err = json.Marshal(envelope{fmt.Sprintf("%x", sha256.Sum256(body)), body})
	check(t, err)
	target := testStore(t)
	check(t, target.Restore(ctx, raw, ""))
	items, err := target.ListAttachments(ctx, p.ID)
	check(t, err)
	if len(items) != 1 || items[0].StoragePath != "" || items[0].ExtractedText != "hello" {
		t.Fatalf("旧版附件恢复异常 %#v", items)
	}
	_, err = target.DeleteAttachment(ctx, p.ID, items[0].ID)
	check(t, err)
	content, err := os.ReadFile(path)
	check(t, err)
	if string(content) != "hello" {
		t.Fatal("旧文件被改动")
	}
}

func TestDeleteAttachmentIsProjectScoped(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	p, err := s.SaveProject(ctx, Project{Name: "附件项目"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.SaveProject(ctx, Project{Name: "另一个项目"})
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.SaveAttachment(ctx, p.ID, "说明.txt", "text/plain", "attachments/test/file", "正文", 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.DeleteAttachment(ctx, other.ID, a.ID); err == nil {
		t.Fatal("deleting another project's attachment should fail")
	}
	got, err := s.ListAttachments(ctx, p.ID)
	if err != nil || len(got) != 1 {
		t.Fatalf("attachment must remain after rejected deletion, got %#v, error %v", got, err)
	}
	path, err := s.DeleteAttachment(ctx, p.ID, a.ID)
	if err != nil || path != a.StoragePath {
		t.Fatalf("delete returned path %q, error %v", path, err)
	}
	got, err = s.ListAttachments(ctx, p.ID)
	if err != nil || len(got) != 0 {
		t.Fatalf("attachments after delete = %#v, error %v", got, err)
	}
}

func TestLegacyBackupGenerations(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	_, err := s.SaveProject(ctx, Project{Name: "旧项目"})
	check(t, err)
	raw, err := s.Backup(ctx, "")
	check(t, err)
	var box envelope
	var data snapshot
	check(t, json.Unmarshal(raw, &box))
	check(t, json.Unmarshal(box.Data, &data))
	data.Version = 1
	for _, names := range [][]string{{"attachments"}, {"ticket_templates"}, {"text_jobs", "text_attempts"}} {
		for _, name := range names {
			delete(data.Tables, name)
		}
		body, err := json.Marshal(data)
		check(t, err)
		raw, err = json.Marshal(envelope{fmt.Sprintf("%x", sha256.Sum256(body)), body})
		check(t, err)
		target := testStore(t)
		check(t, target.Restore(ctx, raw, ""))
		projects, err := target.ListProjects(ctx)
		if err != nil || len(projects) != 1 {
			t.Fatalf("旧数据恢复失败 %v", err)
		}
	}
}
