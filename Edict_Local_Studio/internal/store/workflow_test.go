package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "studio.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

const orderSpec = "# 目标与背景\n提交订单\n# 范围与约束\n限本地\n# 预期行为\n检查库存\n# 验收标准\n- 创建订单\n- 缺货提示"

func TestRequireRealSpecification(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	p, err := s.SaveProject(ctx, Project{Name: "订单"})
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		strings.Replace(orderSpec, "# 验收标准", "# 暂无验收标准", 1),
		strings.Replace(orderSpec, "- 创建订单\n- 缺货提示", "- [ ]", 1),
		orderSpec + "\n# 待决策\n是否预订",
	} {
		d, err := s.CreateDocument(ctx, p.ID, "提交", "需求规格", body)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.CreateTask(ctx, p.ID, "提交", "", d.ID, d.Version); err == nil {
			t.Fatal("草稿被绑定")
		}
		if _, err = s.ConfirmDocument(ctx, d.ID, d.Version); err == nil {
			t.Errorf("不完整的需求被确认 %q", body)
		}
	}
}
