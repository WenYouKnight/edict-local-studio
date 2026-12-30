package store

import (
	"context"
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
	want, err := source.SaveAttachment(ctx, p.ID, "目标说明.txt", "text/plain", "attachments/source/1", "正文内容", 12)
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
	if cloned[0].Name != want.Name || cloned[0].ExtractedText != want.ExtractedText || cloned[0].StoragePath != want.StoragePath {
		t.Fatalf("restored attachment = %#v, want metadata from %#v", cloned[0], want)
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
