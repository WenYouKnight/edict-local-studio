package store

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func startOrder(t *testing.T, s *Store) Task {
	t.Helper()
	ctx := t.Context()
	p, err := s.SaveProject(ctx, Project{Name: "订单"})
	check(t, err)
	d, err := s.CreateDocument(ctx, p.ID, "下单", "需求规格", orderSpec)
	check(t, err)
	_, err = s.ConfirmDocument(ctx, d.ID, d.Version)
	check(t, err)
	task, err := s.CreateTask(ctx, p.ID, "提交订单", "", d.ID, d.Version)
	check(t, err)
	if _, err = s.UpdateTaskStatus(ctx, task.ID, "in_progress"); err == nil {
		t.Fatal("未确认改动范围即可开工")
	}
	check(t, s.EditTask(ctx, task.ID, task.UpdatedAt, task.Title, "", TaskDetails{Priority: "标准", Impact: "simple"}))
	task, err = s.UpdateTaskStatus(ctx, task.ID, "in_progress")
	check(t, err)
	return task
}

func TestDesignAndOpenQuestionBlockDevelopment(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	task := startOrder(t, s)
	update := func(d TaskDetails) {
		t.Helper()
		check(t, s.EditTask(ctx, task.ID, task.UpdatedAt, task.Title, "", d))
		tasks, err := s.ListTasks(ctx, task.ProjectID)
		check(t, err)
		task = tasks[0]
	}
	d := TaskDetails{Priority: "标准", Impact: "design"}
	update(d)
	if _, err := s.UpdateTaskStatus(ctx, task.ID, "in_progress"); err == nil {
		t.Fatal("缺少技术设计仍可开工")
	}
	doc, err := s.CreateDocument(ctx, task.ProjectID, "接口调整", "技术设计", "# 背景与目标\n库存\n# 设计范围\n下单\n# 架构与数据流\n服务端检查\n# 接口与数据结构\n库存数\n# 迁移与兼容\n兼容旧接口\n# 风险与验证\n验证缺货")
	check(t, err)
	d.DesignID, d.DesignVersion = doc.ID, doc.Version
	if err = s.EditTask(ctx, task.ID, task.UpdatedAt, task.Title, "", d); err == nil {
		t.Fatal("草稿设计被绑定")
	}
	_, err = s.ConfirmDocument(ctx, doc.ID, doc.Version)
	check(t, err)
	d.Question = "缺货允许预订吗"
	update(d)
	if _, err = s.UpdateTaskStatus(ctx, task.ID, "in_progress"); err == nil {
		t.Fatal("未解决问题仍可开工")
	}
	d.Question = ""
	update(d)
	_, err = s.UpdateTaskStatus(ctx, task.ID, "in_progress")
	check(t, err)
}

func TestDecisionOverridesApproval(t *testing.T) {
	for _, stage := range []string{"文本建议", "制定计划", "独立审议"} {
		t.Run(stage, func(t *testing.T) {
			s := testStore(t)
			ctx := t.Context()
			task := startOrder(t, s)
			step := PlanStep{Stage: stage, Role: "审核", Goal: "核对库存"}
			if stage == "独立审议" {
				check(t, s.PlanAction(ctx, task.ID, task.UpdatedAt, PlanStep{Stage: "制定计划", Role: "产品", Goal: step.Goal}, "计划"))
				step.Version = 1
			}
			reply := "批准\n[待决策] 是否允许预订？"
			if err := s.PlanAction(ctx, task.ID, task.UpdatedAt, step, reply); err != ErrDecisionRequired {
				t.Fatal(err)
			}
			if err := s.PlanAction(ctx, task.ID, task.UpdatedAt, step, reply); err == nil {
				t.Fatal("旧答复重复登记")
			}
			day := time.Now().Format(time.DateOnly)
			report, err := s.GenerateWeeklyReport(ctx, day, day, task.ProjectID)
			check(t, err)
			if strings.Count(report.Sections.Risks, task.Title) != 1 || report.Sections.Completed != "" {
				t.Fatal(report.Sections)
			}
			plans, err := s.Plans(ctx, task.ID)
			check(t, err)
			if len(plans) > 0 && plans[0].State == "批准" {
				t.Fatal("未解决的问题被批准")
			}
		})
	}
}

func TestArchivedTaskRejectsLateDecision(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	task := startOrder(t, s)
	check(t, s.ArchiveProject(ctx, task.ProjectID))
	err := s.PlanAction(ctx, task.ID, task.UpdatedAt, PlanStep{Stage: "文本建议", Role: "审核"}, "[待决策] 规则")
	if err == nil || err == ErrDecisionRequired {
		t.Fatal("归档后仍能阻塞任务")
	}
	check(t, s.RestoreProject(ctx, task.ProjectID))
	tasks, err := s.ListTasks(ctx, task.ProjectID)
	check(t, err)
	if tasks[0].Status != "in_progress" || tasks[0].UpdatedAt != task.UpdatedAt {
		t.Fatal(tasks)
	}
}

func TestPendingDecisionStopsHandoff(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	task := startOrder(t, s)
	step := PlanStep{Stage: "制定计划", Goal: "下单", Role: "产品"}
	check(t, s.PlanAction(ctx, task.ID, task.UpdatedAt, step, "检查库存"))
	step.Stage, step.Role, step.Version = "独立审议", "审查", 1
	check(t, s.PlanAction(ctx, task.ID, task.UpdatedAt, step, "批准\n范围明确"))
	check(t, s.AddJob(ctx, task.ID, 1, "核对库存", nil))
	check(t, s.AddJob(ctx, task.ID, 1, "编写用例", []int{1}))
	role := Role{Name: "测试", Department: "质量审核"}
	ref := JobRef{TaskID: task.ID, Version: 1, Number: 1}
	prompt, _, err := s.JobPrompt(ctx, ref, role, "", "")
	check(t, err)
	_, attempt, err := s.JobPrompt(ctx, ref, role, "local", prompt)
	check(t, err)
	check(t, s.FinishJob(ctx, ref, attempt, "建议\n- [待决策] 缺货是否预订？", "已完成"))
	items, err := s.ListTasks(ctx, task.ProjectID)
	check(t, err)
	if items[0].Status != "blocked" || !strings.Contains(items[0].Details.Question, "缺货是否预订") {
		t.Fatal("问题未阻塞任务")
	}
	plans, err := s.Plans(ctx, task.ID)
	check(t, err)
	if len(plans[0].Outputs) != 0 {
		t.Fatal("含未决问题的产物已登记")
	}
	ref.Number++
	if _, _, err = s.JobPrompt(ctx, ref, role, "", ""); err == nil {
		t.Fatal("下游未停止")
	}
	if _, err = s.UpdateTaskStatus(ctx, task.ID, "in_progress"); err == nil {
		t.Fatal("未解决问题即可复工")
	}
}

func TestCommandIsNotVerification(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	task := startOrder(t, s)
	if err := s.SetTestCommand(ctx, task.ID, task.UpdatedAt, 3, "invalid"); err == nil {
		t.Fatal("未知验收项")
	}
	check(t, s.SetTestCommand(ctx, task.ID, task.UpdatedAt, 1, "go test ./orders"))
	r, err := s.TaskReview(ctx, task.ID)
	check(t, err)
	if r.Commands[0] != "go test ./orders" || r.Results[0] != "" || r.Artifact != "" {
		t.Fatal(r)
	}
	tasks, err := s.ListTasks(ctx, task.ProjectID)
	check(t, err)
	if err = s.RecordVerification(ctx, task.ID, task.UpdatedAt, 1, "A", "旧页面", true); err == nil {
		t.Fatal("旧页面提交被接受")
	}
	check(t, s.RecordVerification(ctx, task.ID, tasks[0].UpdatedAt, 1, "A", "缺货", false))
	r, err = s.TaskReview(ctx, task.ID)
	check(t, err)
	if r.Results[0] != "fail" || !strings.Contains(r.History[0].Detail, "go test ./orders") {
		t.Fatal(r)
	}
}

func TestDeliveryRequiresSameBuildAndRound(t *testing.T) {
	s := testStore(t)
	task := startOrder(t, s)
	ctx := t.Context()
	move := func(status string) {
		next, err := s.UpdateTaskStatus(ctx, task.ID, status)
		check(t, err)
		task = next
	}
	record := func(index int, build string, passed bool) {
		check(t, s.RecordVerification(ctx, task.ID, task.UpdatedAt, index, build, "核对库存", passed))
		tasks, err := s.ListTasks(ctx, task.ProjectID)
		check(t, err)
		task = tasks[0]
	}
	reject := func() {
		t.Helper()
		if _, err := s.UpdateTaskStatus(ctx, task.ID, "done"); err == nil {
			t.Fatal("无效证据通过验收")
		}
	}
	move("review")
	reject()
	record(1, "A", true)
	record(2, "B", true)
	reject()
	record(1, "B", false)
	reject()
	record(1, "B", true)
	move("in_progress")
	move("review")
	reject()
	record(1, "B", true)
	record(2, "B", true)
	move("done")
}

func TestWeeklyReportScopeAndSources(t *testing.T) {
	s := testStore(t)
	task := startOrder(t, s)
	ctx := t.Context()
	now := time.Now()
	day := now.Format(time.DateOnly)
	other, err := s.SaveProject(ctx, Project{Name: "客服"})
	check(t, err)
	_, err = s.CreateWorkLog(ctx, other.ID, "support", "处理咨询", day)
	check(t, err)
	_, err = s.CreateWorkLog(ctx, "", "meeting", "例会", day)
	check(t, err)
	_, err = s.CreateWorkLog(ctx, "", "meeting", "跨周", now.AddDate(0, 0, -7).Format(time.DateOnly))
	check(t, err)
	check(t, s.RecordVerification(ctx, task.ID, task.UpdatedAt, 1, "A", "缺货", false))
	report, err := s.GenerateWeeklyReport(ctx, day, day, "")
	check(t, err)
	if report.Sections.Completed != "" || !strings.Contains(report.Sections.Risks, "未通过") || len(report.Sources) != 4 {
		t.Fatalf("周报分类或来源错误 %+v", report)
	}
	md, err := s.ExportWeeklyReportMarkdown(ctx, report.ID)
	check(t, err)
	if !strings.Contains(md, "例会") || !strings.Contains(md, "处理咨询") || strings.Contains(md, "跨周") {
		t.Fatal(md)
	}
	scoped, err := s.GenerateWeeklyReport(ctx, day, day, task.ProjectID)
	check(t, err)
	if len(scoped.Sources) != 2 || scoped.Sections.Miscellaneous != "" {
		t.Fatalf("混入其他项目 %+v", scoped)
	}
}

func TestReportExportRespectsEditsAndLocalPrivacy(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	day := "2026-12-18"
	_, err := s.CreateWorkLog(ctx, "", "meeting", "已从正文删除的内部讨论", day)
	check(t, err)
	r, err := s.GenerateWeeklyReport(ctx, day, day, "")
	check(t, err)
	r.Sections.Miscellaneous = "整理订单 D:\\my code\\internal\\order.go:44\n联调 \\\\host\\share\\api\nfile:///D:/temp/demo.md\n确认接口 https://example.org/api C:/private/order.go"
	saved, err := s.UpdateWeeklyReport(ctx, r.ID, r.Sections)
	check(t, err)
	md, err := s.ExportWeeklyReportMarkdown(ctx, r.ID)
	check(t, err)
	if len(saved.Sources) != 1 || !strings.Contains(md, "https://example.org/api") {
		t.Fatal(md)
	}
	for _, private := range []string{"内部讨论", "order.go", "share", "demo.md", "来源记录"} {
		if strings.Contains(md, private) {
			t.Errorf("周报带出 %q", private)
		}
	}
}

func TestRestoreProjectAndDatabase(t *testing.T) {
	s := testStore(t)
	task := startOrder(t, s)
	ctx := t.Context()
	check(t, s.RecordVerification(ctx, task.ID, task.UpdatedAt, 1, "A", "已检查", true))
	for _, scope := range []string{task.ProjectID, ""} {
		raw, err := s.Backup(ctx, scope)
		check(t, err)
		dest := testStore(t)
		name := ""
		if scope != "" {
			name = "副本"
		}
		if err = dest.Restore(ctx, bytes.Replace(raw, []byte("已检查"), []byte("被改写"), 1), name); err == nil {
			t.Fatal("被改写的备份通过校验")
		}
		check(t, dest.Restore(ctx, raw, name))
		check(t, dest.Health(ctx))
		projects, err := dest.ListProjects(ctx)
		check(t, err)
		if len(projects) != 1 || (projects[0].ID == task.ProjectID) != (scope == "") {
			t.Fatal(projects)
		}
		tasks, err := dest.ListTasks(ctx, projects[0].ID)
		check(t, err)
		if len(tasks) != 1 || tasks[0].DocumentVersion != 1 {
			t.Fatal(tasks)
		}
		review, err := dest.TaskReview(ctx, tasks[0].ID)
		check(t, err)
		if len(review.Results) != 2 || review.Results[0] != "pass" || review.Artifact != "A" {
			t.Fatal(review)
		}
	}
}
