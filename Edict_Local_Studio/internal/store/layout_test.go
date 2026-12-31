package store

import (
	"path/filepath"
	"testing"
)

func TestLayoutGate(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	p, err := s.SaveProject(ctx, Project{Name: "商城", Folders: []Folder{{Path: filepath.Join(t.TempDir(), "web"), Role: "前端"}}})
	check(t, err)
	spec, err := s.CreateDocument(ctx, p.ID, "订单页面", "需求规格", orderSpec)
	check(t, err)
	_, err = s.ConfirmDocument(ctx, spec.ID, 1)
	check(t, err)
	task, err := s.CreateTask(ctx, p.ID, "订单", "", spec.ID, 1)
	check(t, err)
	check(t, s.EditTask(ctx, task.ID, task.UpdatedAt, task.Title, "", TaskDetails{Priority: "标准", Impact: "simple"}))
	blocked := func() {
		t.Helper()
		if _, err := s.UpdateTaskStatus(ctx, task.ID, "in_progress"); err == nil {
			t.Fatal("缺少有效布局仍能开工")
		}
	}
	blocked()
	key := spec.ID + ":v1"
	if _, err = s.CreateDocument(ctx, p.ID, key, "页面原型", "{}"); err == nil {
		t.Fatal("无效原型被保存")
	}
	body := `{"pages":[{"title":"订单","layout":"table","columns":["编号"],"actions":["新增"]}]}`
	layout, err := s.CreateDocument(ctx, p.ID, key, "页面原型", body)
	check(t, err)
	blocked()
	_, err = s.ConfirmDocument(ctx, layout.ID, 1)
	check(t, err)
	task, err = s.UpdateTaskStatus(ctx, task.ID, "in_progress")
	check(t, err)
	job, err := s.Execution(ctx, task.ID, task.UpdatedAt, false)
	check(t, err)
	if job.Layout != body {
		t.Fatal("未读取已确认布局")
	}
	_, err = s.ReviseDocument(ctx, layout.ID, body)
	check(t, err)
	if _, err = s.Execution(ctx, task.ID, task.UpdatedAt, true); err == nil {
		t.Fatal("新布局未确认仍可写入")
	}
	_, err = s.ConfirmDocument(ctx, layout.ID, 2)
	check(t, err)
	tasks, err := s.ListTasks(ctx, p.ID)
	check(t, err)
	if tasks[0].Status != "ready" {
		t.Fatal("未重置任务")
	}
	task, err = s.UpdateTaskStatus(ctx, task.ID, "in_progress")
	check(t, err)
	_, err = s.ReviseDocument(ctx, spec.ID, orderSpec)
	check(t, err)
	if _, err = s.Execution(ctx, task.ID, task.UpdatedAt, false); err == nil {
		t.Fatal("需求修订未阻止重试")
	}
}
