package store

import (
	"context"
	"strings"
	"testing"
)

func TestValidateOwnerAcceptsCustomDepartment(t *testing.T) {
	if err := validateOwner("市场调研", "小林"); err != nil {
		t.Fatalf("custom department should be accepted: %v", err)
	}
}

func TestValidateOwnerRejectsInvalidDepartment(t *testing.T) {
	tests := []struct {
		name       string
		department string
	}{
		{name: "empty", department: "  "},
		{name: "newline", department: "运营\n越权"},
		{name: "tab", department: "运营\t支持"},
		{name: "too long", department: strings.Repeat("部", 81)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateOwner(tt.department, "小林"); err == nil {
				t.Fatal("expected invalid department to be rejected")
			}
		})
	}
}

func TestSaveRoleTrimsCustomDepartmentAndApplicationBackupRestoresIt(t *testing.T) {
	ctx := context.Background()
	source := testStore(t)
	role := Role{
		Name:       "调研分析",
		Department: "  市场研究  ",
		Inputs:     "研究问题",
		Outputs:    "证据与结论",
		Done:       "结论可追溯到来源",
	}
	if err := source.SaveRole(ctx, role); err != nil {
		t.Fatal(err)
	}
	backup, err := source.Backup(ctx, "")
	if err != nil {
		t.Fatal(err)
	}

	restored := testStore(t)
	if err = restored.Restore(ctx, backup, ""); err != nil {
		t.Fatal(err)
	}
	roles, err := restored.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range roles {
		if got.Name == role.Name {
			if got.Department != "市场研究" {
				t.Fatalf("department was not normalized: %q", got.Department)
			}
			return
		}
	}
	t.Fatal("custom role missing after application backup restore")
}
