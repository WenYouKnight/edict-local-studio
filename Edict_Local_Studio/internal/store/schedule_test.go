package store

import "testing"

func TestScheduleRequiresConfirmedRequirementAndProjectMember(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	p1, err := s.SaveProject(ctx, Project{Name: "项目一"})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := s.SaveProject(ctx, Project{Name: "项目二"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, p1.ID, "订单导出", "需求规格", orderSpec)
	if err != nil {
		t.Fatal(err)
	}
	member, err := s.SaveTeamMember(ctx, TeamMember{Name: "张三", Role: "后端开发"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AddProjectMember(ctx, p1.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.AddProjectMember(ctx, p2.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ListProjectMembers(ctx, p2.ID); err != nil || len(got) != 1 || got[0].ID != member.ID {
		t.Fatalf("reusable team member missing: %#v, %v", got, err)
	}
	input := ScheduleItem{ProjectID: p1.ID, DocumentID: doc.ID, DocumentVersion: doc.Version, Requester: "王五", MemberID: member.ID, DueDate: "2027-01-20", Status: "planned"}
	if _, err = s.SaveSchedule(ctx, input); err == nil {
		t.Fatal("draft requirement accepted for schedule")
	}
	if _, err = s.CreateTask(ctx, p1.ID, "export", "", doc.ID, doc.Version); err == nil {
		t.Fatal("draft requirement unexpectedly accepted as task")
	}
	if _, err = s.SaveSchedule(ctx, ScheduleItem{ProjectID: p2.ID, DocumentID: doc.ID, DocumentVersion: doc.Version, MemberID: member.ID, DueDate: "2027-01-20"}); err == nil {
		t.Fatal("requirement from another project accepted")
	}
	if _, err = s.ConfirmDocument(ctx, doc.ID, doc.Version); err != nil {
		t.Fatal(err)
	}
	created, saveErr := s.SaveSchedule(ctx, input)
	if saveErr != nil {
		t.Fatal(saveErr)
	}
	if created.Requester != "王五" {
		t.Fatalf("requester not saved: %q", created.Requester)
	}
	listed, listErr := s.ListSchedule(ctx, p1.ID)
	if listErr != nil || len(listed) != 1 || listed[0].Requester != "王五" {
		t.Fatalf("requester not listed: %#v, %v", listed, listErr)
	}
	if _, err = s.SaveSchedule(ctx, input); err == nil {
		t.Fatal("duplicate schedule entry accepted")
	}
}

func TestScheduleProgressUsesOptimisticRevision(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	p, err := s.SaveProject(ctx, Project{Name: "项目"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, p.ID, "需求", "需求规格", orderSpec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConfirmDocument(ctx, doc.ID, doc.Version); err != nil {
		t.Fatal(err)
	}
	m, err := s.SaveTeamMember(ctx, TeamMember{Name: "李四", Role: "测试"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AddProjectMember(ctx, p.ID, m.ID); err != nil {
		t.Fatal(err)
	}
	x, err := s.SaveSchedule(ctx, ScheduleItem{ProjectID: p.ID, DocumentID: doc.ID, DocumentVersion: doc.Version, MemberID: m.ID, DueDate: "2027-01-20"})
	if err != nil {
		t.Fatal(err)
	}
	if x.Requester != "我" {
		t.Fatalf("default requester=%q", x.Requester)
	}
	updated, err := s.UpdateSchedule(ctx, x.ID, x.UpdatedAt, "in_progress", "已完成接口联调")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "in_progress" || updated.Progress != "已完成接口联调" || updated.UpdatedAt == x.UpdatedAt {
		t.Fatalf("unexpected update: %#v", updated)
	}
	if _, err = s.UpdateSchedule(ctx, x.ID, x.UpdatedAt, "completed", "过期更新"); err == nil {
		t.Fatal("stale progress update accepted")
	}
	if err = s.RemoveProjectMember(ctx, p.ID, m.ID); err == nil {
		t.Fatal("assigned project member removed")
	}
}

func TestScheduleAcceptanceAndTimeline(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	p, err := s.SaveProject(ctx, Project{Name: "交付"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := s.CreateDocument(ctx, p.ID, "订单", "需求规格", orderSpec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConfirmDocument(ctx, doc.ID, doc.Version); err != nil {
		t.Fatal(err)
	}
	member := func(name string) TeamMember {
		m, e := s.SaveTeamMember(ctx, TeamMember{Name: name, Department: "研发", Notes: "负责人"})
		if e != nil {
			t.Fatal(e)
		}
		if e = s.AddProjectMember(ctx, p.ID, m.ID); e != nil {
			t.Fatal(e)
		}
		return m
	}
	a, b := member("甲"), member("乙")
	x, err := s.SaveSchedule(ctx, ScheduleItem{ProjectID: p.ID, DocumentID: doc.ID, DocumentVersion: doc.Version, MemberID: a.ID, DueDate: "2027-01-10", Progress: "初始"})
	if err != nil {
		t.Fatal(err)
	}
	c := ScheduleChange{ID: x.ID, Expected: x.UpdatedAt, Requester: "王", MemberID: b.ID, DueDate: "2027-01-11", Status: "planned"}
	if s.ChangeSchedule(ctx, c) == nil {
		t.Fatal("missing reason accepted")
	}
	c.Reason = "依赖延迟"
	apply := func(status, decision, progress string) ScheduleItem {
		c.Status = status
		c.Decision = decision
		c.Progress = progress
		if e := s.ChangeSchedule(ctx, c); e != nil {
			t.Fatal(e)
		}
		list, e := s.ListSchedule(ctx, p.ID)
		if e != nil || len(list) != 1 {
			t.Fatal(e)
		}
		c.Expected = list[0].UpdatedAt
		return list[0]
	}
	y := apply("planned", "", "")
	if y.ProgressAt != x.ProgressAt || y.Progress != "初始" || y.Extensions != 1 || y.OriginalDue != x.DueDate || y.MemberName != "乙" {
		t.Fatal(y)
	}
	if _, e := s.UpdateSchedule(ctx, x.ID, c.Expected, "completed", ""); e == nil {
		t.Fatal("bypassed acceptance")
	}
	apply("testing", "", "联调")
	apply("review", "", "")
	c.Decision = "reject"
	if s.ChangeSchedule(ctx, c) == nil {
		t.Fatal("missing rejection reason accepted")
	}
	if apply("review", "reject", "退回修改").Status != "in_progress" {
		t.Fatal("rejection failed")
	}
	apply("review", "", "修复")
	z := apply("review", "accept", "")
	if z.Status != "completed" || z.CompletedAt == "" || z.Progress != "修复" {
		t.Fatal(z)
	}
	if s.ChangeSchedule(ctx, c) == nil {
		t.Fatal("completed schedule edited")
	}
	if e := s.migrate(ctx); e != nil {
		t.Fatal(e)
	}
	h, e := s.ScheduleHistory(ctx, x.ID)
	if e != nil || len(h) != 7 || h[0].Changes != "验收通过" || h[5].Reason != "依赖延迟" || h[6].Progress != "初始" {
		t.Fatalf("%+v %v", h, e)
	}
}
