package store

import (
	"context"
	"strings"
	"testing"
)

func TestTicketTemplateCRUDAndValidation(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	want := TicketTemplate{Name: "市场调研", Title: "分析目标市场", Department: "研究", Criteria: "证据可追溯"}
	if err := s.SaveTicketTemplate(ctx, &want); err != nil {
		t.Fatal(err)
	}
	if want.ID == "" {
		t.Fatal("save did not assign a stable ID")
	}
	want.Title = "竞品分析"
	if err := s.SaveTicketTemplate(ctx, &want); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListTicketTemplates(ctx)
	if err != nil || len(got) != 1 || got[0].Title != want.Title || got[0].ID != want.ID {
		t.Fatalf("ListTicketTemplates() = %#v, %v", got, err)
	}
	invalid := []TicketTemplate{
		{Name: " ", Title: "标题", Department: "部门", Criteria: "条件"},
		{Name: strings.Repeat("名", 81), Title: "标题", Department: "部门", Criteria: "条件"},
		{Name: "名称", Title: "标题\n越权", Department: "部门", Criteria: "条件"},
		{Name: "名称", Title: "标题", Department: "部门", Criteria: strings.Repeat("条", 4001)},
	}
	for _, item := range invalid {
		if err := s.SaveTicketTemplate(ctx, &item); err == nil {
			t.Errorf("invalid template accepted: %#v", item)
		}
	}
	if err := s.DeleteTicketTemplate(ctx, want.ID); err != nil {
		t.Fatal(err)
	}
	got, err = s.ListTicketTemplates(ctx)
	if err != nil || len(got) != 0 {
		t.Fatalf("templates after delete = %#v, %v", got, err)
	}
}

func TestTicketTemplateBackupScopeAndRestore(t *testing.T) {
	ctx := context.Background()
	s := testStore(t)
	template := TicketTemplate{Name: "内容", Criteria: "可验收"}
	if err := s.SaveTicketTemplate(ctx, &template); err != nil {
		t.Fatal(err)
	}
	appBackup, err := s.Backup(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	project, err := s.SaveProject(ctx, Project{Name: "示例项目"})
	if err != nil {
		t.Fatal(err)
	}
	projectBackup, err := s.Backup(ctx, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	restored := testStore(t)
	if err := restored.Restore(ctx, appBackup, ""); err != nil {
		t.Fatal(err)
	}
	got, err := restored.ListTicketTemplates(ctx)
	if err != nil || len(got) != 1 || got[0].Name != template.Name {
		t.Fatalf("application restore = %#v, %v", got, err)
	}
	projectTarget := testStore(t)
	if err := projectTarget.Restore(ctx, projectBackup, "复制项目"); err != nil {
		t.Fatal(err)
	}
	got, err = projectTarget.ListTicketTemplates(ctx)
	if err != nil || len(got) != 0 {
		t.Fatalf("project restore should not include global templates: %#v, %v", got, err)
	}
}
