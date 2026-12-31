package store

import (
	"context"
	"database/sql"
	"errors"

	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// TeamMember is a reusable person record that can be assigned to multiple projects.
type TeamMember struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	Department string `json:"department"`
	Notes      string `json:"notes"`
}

// ScheduleItem tracks a confirmed requirement, its project assignee, deadline, and progress.
type ScheduleItem struct {
	ID              string `json:"id"`
	ProjectID       string `json:"projectId"`
	ProjectName     string `json:"projectName"`
	DocumentID      string `json:"documentId"`
	DocumentVersion int    `json:"documentVersion"`
	DocumentTitle   string `json:"documentTitle"`
	Requester       string `json:"requester"`
	MemberID        string `json:"memberId"`
	MemberName      string `json:"memberName"`
	MemberRole      string `json:"memberRole"`
	DueDate         string `json:"dueDate"`
	Status          string `json:"status"`
	Progress        string `json:"progress"`
	CreatedAt       string `json:"createdAt"`
	OriginalDue     string `json:"originalDue"`
	Extensions      int    `json:"extensions"`
	ProgressAt      string `json:"progressAt"`
	CompletedAt     string `json:"completedAt"`
	UpdatedAt       string `json:"updatedAt"`
}

// ListTeamMembers returns the reusable local team directory.
func (s *Store) ListTeamMembers(ctx context.Context) ([]TeamMember, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,role,department,notes FROM team_members ORDER BY name COLLATE NOCASE,id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]TeamMember, 0)
	for rows.Next() {
		var m TeamMember
		if err := rows.Scan(&m.ID, &m.Name, &m.Role, &m.Department, &m.Notes); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

// SaveTeamMember creates or updates a reusable team member.
func (s *Store) SaveTeamMember(ctx context.Context, m TeamMember) (TeamMember, error) {
	m.Name = strings.TrimSpace(m.Name)
	m.Role = strings.TrimSpace(m.Role)
	m.Department = strings.TrimSpace(m.Department)
	m.Notes = strings.TrimSpace(m.Notes)
	if len([]rune(m.Department)) > 80 || len([]rune(m.Notes)) > 500 {
		return m, errors.New("部门最多 80 字，备注最多 500 字")
	}
	if m.Name == "" || len([]rune(m.Name)) > 80 || strings.IndexFunc(m.Name, unicode.IsControl) >= 0 {
		return TeamMember{}, errors.New("请填写有效的成员姓名（最多 80 个字符）")
	}
	if len([]rune(m.Role)) > 120 || strings.IndexFunc(m.Role, unicode.IsControl) >= 0 {
		return TeamMember{}, errors.New("成员职责不能超过 120 个字符或包含控制字符")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if strings.TrimSpace(m.ID) == "" {
		m.ID = uuid.NewString()
		_, err := s.db.ExecContext(ctx, "INSERT INTO team_members(id,name,role,department,notes,created_at,updated_at) VALUES(?,?,?,?,?,?,?)", m.ID, m.Name, m.Role, m.Department, m.Notes, now, now)
		return m, err
	}
	result, err := s.db.ExecContext(ctx, "UPDATE team_members SET name=?,role=?,department=?,notes=?,updated_at=? WHERE id=?", m.Name, m.Role, m.Department, m.Notes, now, m.ID)
	if err != nil {
		return TeamMember{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return TeamMember{}, err
	}
	if n == 0 {
		return TeamMember{}, sql.ErrNoRows
	}
	return m, nil
}

// AddProjectMember adds an existing reusable person to a project.
func (s *Store) AddProjectMember(ctx context.Context, projectID, memberID string) error {
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(memberID) == "" {
		return errors.New("请选择项目成员")
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO project_members(project_id,member_id,added_at) VALUES(?,?,?) ON CONFLICT(project_id,member_id) DO NOTHING", projectID, memberID, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

// RemoveProjectMember removes a person from a project when no schedule item is assigned to them.
func (s *Store) RemoveProjectMember(ctx context.Context, projectID, memberID string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM project_members WHERE project_id=? AND member_id=? AND NOT EXISTS (SELECT 1 FROM project_schedule WHERE project_id=? AND member_id=?)", projectID, memberID, projectID, memberID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("成员仍被排期使用，或已不在项目中")
	}
	return nil
}

// ListProjectMembers returns members assigned to a project.
func (s *Store) ListProjectMembers(ctx context.Context, projectID string) ([]TeamMember, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT m.id,m.name,m.role,m.department,m.notes FROM project_members p JOIN team_members m ON m.id=p.member_id WHERE p.project_id=? ORDER BY m.name COLLATE NOCASE,m.id", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]TeamMember, 0)
	for rows.Next() {
		var m TeamMember
		if err := rows.Scan(&m.ID, &m.Name, &m.Role, &m.Department, &m.Notes); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

// ListSchedule returns one project's schedule, or all active projects when projectID is empty.
func (s *Store) ListSchedule(ctx context.Context, projectID string) ([]ScheduleItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id,s.project_id,p.name,s.document_id,s.document_version,d.title,s.requester,s.member_id,m.name,m.role,s.due_date,COALESCE(NULLIF(s.phase,''),s.status),s.progress,s.created_at,s.updated_at,s.original_due,s.extensions,s.progress_at,s.completed_at
FROM project_schedule s JOIN projects p ON p.id=s.project_id JOIN documents d ON d.id=s.document_id JOIN team_members m ON m.id=s.member_id
WHERE p.archived_at IS NULL AND (?='' OR s.project_id=?) ORDER BY s.due_date,s.updated_at DESC`, projectID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]ScheduleItem, 0)
	for rows.Next() {
		var x ScheduleItem
		if err := rows.Scan(&x.ID, &x.ProjectID, &x.ProjectName, &x.DocumentID, &x.DocumentVersion, &x.DocumentTitle, &x.Requester, &x.MemberID, &x.MemberName, &x.MemberRole, &x.DueDate, &x.Status, &x.Progress, &x.CreatedAt, &x.UpdatedAt, &x.OriginalDue, &x.Extensions, &x.ProgressAt, &x.CompletedAt); err != nil {
			return nil, err
		}
		items = append(items, x)
	}
	return items, rows.Err()
}

// SaveSchedule creates a schedule entry for a confirmed requirement assigned to a project member.
func (s *Store) SaveSchedule(ctx context.Context, x ScheduleItem) (ScheduleItem, error) {
	x.ProjectID = strings.TrimSpace(x.ProjectID)
	x.DocumentID = strings.TrimSpace(x.DocumentID)
	x.MemberID = strings.TrimSpace(x.MemberID)
	x.DueDate = strings.TrimSpace(x.DueDate)
	x.Progress = strings.TrimSpace(x.Progress)
	x.Requester = strings.TrimSpace(x.Requester)
	if x.Requester == "" {
		x.Requester = "我"
	}
	if len([]rune(x.Requester)) > 80 || strings.IndexFunc(x.Requester, unicode.IsControl) >= 0 {
		return ScheduleItem{}, errors.New("需求人最多 80 个字符且不能包含控制字符")
	}
	if x.ProjectID == "" || x.DocumentID == "" || x.MemberID == "" {
		return ScheduleItem{}, errors.New("项目、已确认需求和负责人均为必填项")
	}
	if err := validDate(x.DueDate); err != nil {
		return ScheduleItem{}, err
	}
	if x.Status == "" {
		x.Status = "planned"
	}
	if x.Status != "planned" && x.Status != "in_progress" && x.Status != "blocked" {
		return ScheduleItem{}, errors.New("请核对排期状态")
	}
	if len([]rune(x.Progress)) > 2000 {
		return ScheduleItem{}, errors.New("进度说明不能超过 2000 个字符")
	}
	var confirmed int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM documents d JOIN document_versions v ON v.document_id=d.id WHERE d.id=? AND d.project_id=? AND d.kind IN ('需求规格','缺陷规格') AND v.version=? AND v.status='confirmed'`, x.DocumentID, x.ProjectID, x.DocumentVersion).Scan(&confirmed)
	if err != nil {
		return ScheduleItem{}, err
	}
	if confirmed != 1 {
		return ScheduleItem{}, errors.New("排期必须关联本项目已确认的需求文档")
	}
	var member int
	err = s.db.QueryRowContext(ctx, "SELECT count(*) FROM project_members WHERE project_id=? AND member_id=?", x.ProjectID, x.MemberID).Scan(&member)
	if err != nil {
		return ScheduleItem{}, err
	}
	if member != 1 {
		return ScheduleItem{}, errors.New("负责人尚未加入该项目")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	x.ID = uuid.NewString()
	x.CreatedAt = now
	x.UpdatedAt = now
	x.OriginalDue = x.DueDate
	x.ProgressAt = now
	x.CompletedAt = ""
	x.Extensions = 0
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ScheduleItem{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, "INSERT INTO project_schedule(id,project_id,document_id,document_version,requester,member_id,due_date,status,progress,created_at,updated_at,original_due,progress_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)", x.ID, x.ProjectID, x.DocumentID, x.DocumentVersion, x.Requester, x.MemberID, x.DueDate, x.Status, x.Progress, now, now, x.DueDate, now)
	if err != nil {
		return ScheduleItem{}, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO schedule_events(schedule_id,status,progress,created_at,changes) SELECT ?,?,?,?, '创建排期 · 需求人 ' || ? || ' · 负责人 ' || name || ' · 截止 ' || ? FROM team_members WHERE id=?", x.ID, x.Status, x.Progress, now, x.Requester, x.DueDate, x.MemberID)
	if err != nil {
		return ScheduleItem{}, err
	}
	if err = tx.Commit(); err != nil {
		return ScheduleItem{}, err
	}
	return x, nil
}

// ScheduleEvent is an immutable progress or assignment entry, newest first.
type ScheduleEvent struct {
	Status    string `json:"status"`
	Progress  string `json:"progress"`
	Changes   string `json:"changes"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"createdAt"`
}

// ScheduleHistory loads all changes for one schedule.
func (s *Store) ScheduleHistory(ctx context.Context, id string) ([]ScheduleEvent, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT status,progress,changes,reason,created_at FROM schedule_events WHERE schedule_id=? ORDER BY id DESC", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []ScheduleEvent{}
	for rows.Next() {
		var e ScheduleEvent
		if err = rows.Scan(&e.Status, &e.Progress, &e.Changes, &e.Reason, &e.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

// ScheduleChange combines assignment, progress and optional acceptance decisions.
type ScheduleChange struct {
	ID        string `json:"id"`
	Expected  string `json:"expected"`
	Requester string `json:"requester"`
	MemberID  string `json:"memberId"`
	DueDate   string `json:"dueDate"`
	Status    string `json:"status"`
	Progress  string `json:"progress"`
	Reason    string `json:"reason"`
	Decision  string `json:"decision"`
}

// UpdateSchedule records progress for older callers.
func (s *Store) UpdateSchedule(ctx context.Context, id, expected, status, progress string) (ScheduleItem, error) {
	return s.changeSchedule(ctx, ScheduleChange{ID: id, Expected: expected, Status: status, Progress: progress}, false, true)
}

// EditSchedule preserves the legacy assignment-only operation.
func (s *Store) EditSchedule(ctx context.Context, id, expected, requester, memberID, dueDate string) error {
	_, err := s.changeSchedule(ctx, ScheduleChange{ID: id, Expected: expected, Requester: requester, MemberID: memberID, DueDate: dueDate}, true, false)
	return err
}

// ChangeSchedule commits the current projection and timeline together.
func (s *Store) ChangeSchedule(ctx context.Context, c ScheduleChange) error {
	_, err := s.changeSchedule(ctx, c, true, true)
	return err
}

func (s *Store) changeSchedule(ctx context.Context, c ScheduleChange, assignment, progress bool) (ScheduleItem, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ScheduleItem{}, err
	}
	defer tx.Rollback()
	var x ScheduleItem
	err = tx.QueryRowContext(ctx, `SELECT s.id,s.project_id,p.name,s.document_id,s.document_version,d.title,s.requester,s.member_id,m.name,m.role,s.due_date,COALESCE(NULLIF(s.phase,''),s.status),s.progress,s.created_at,s.updated_at,s.original_due,s.extensions,s.progress_at,s.completed_at
 FROM project_schedule s JOIN projects p ON p.id=s.project_id JOIN documents d ON d.id=s.document_id JOIN team_members m ON m.id=s.member_id WHERE s.id=? AND p.archived_at IS NULL`, c.ID).Scan(&x.ID, &x.ProjectID, &x.ProjectName, &x.DocumentID, &x.DocumentVersion, &x.DocumentTitle, &x.Requester, &x.MemberID, &x.MemberName, &x.MemberRole, &x.DueDate, &x.Status, &x.Progress, &x.CreatedAt, &x.UpdatedAt, &x.OriginalDue, &x.Extensions, &x.ProgressAt, &x.CompletedAt)
	if err != nil {
		return x, err
	}
	if x.UpdatedAt != c.Expected {
		return x, errors.New("排期已更新，请刷新后重试")
	}
	if x.Status == "completed" {
		return x, errors.New("已验收的排期不能修改")
	}
	if !assignment {
		c.Requester = x.Requester
		c.MemberID = x.MemberID
		c.DueDate = x.DueDate
	}
	if !progress {
		c.Status = x.Status
	}
	c.Requester = strings.TrimSpace(c.Requester)
	c.Progress = strings.TrimSpace(c.Progress)
	c.Reason = strings.TrimSpace(c.Reason)
	if c.Requester == "" || len([]rune(c.Requester)) > 80 || strings.IndexFunc(c.Requester, unicode.IsControl) >= 0 {
		return x, errors.New("请填写有效需求人（最多 80 字）")
	}
	if len([]rune(c.Progress)) > 2000 || len([]rune(c.Reason)) > 500 {
		return x, errors.New("进度最多 2000 字，延期原因最多 500 字")
	}
	if err = validDate(c.DueDate); err != nil {
		return x, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	changes := []string{}
	if c.Requester != x.Requester {
		changes = append(changes, "需求人 "+x.Requester+" → "+c.Requester)
	}
	if c.MemberID != x.MemberID {
		var name, role string
		err = tx.QueryRowContext(ctx, "SELECT m.name,m.role FROM project_members pm JOIN team_members m ON m.id=pm.member_id WHERE pm.project_id=? AND m.id=?", x.ProjectID, c.MemberID).Scan(&name, &role)
		if err == sql.ErrNoRows {
			return x, errors.New("负责人尚未加入该项目")
		}
		if err != nil {
			return x, err
		}
		changes = append(changes, "负责人 "+x.MemberName+" → "+name)
		x.MemberName = name
		x.MemberRole = role
	}
	if c.DueDate > x.DueDate {
		if c.Reason == "" {
			return x, errors.New("请填写延期原因")
		}
		x.Extensions++
	} else {
		c.Reason = ""
	}
	if c.DueDate != x.DueDate {
		changes = append(changes, "截止 "+x.DueDate+" → "+c.DueDate)
	}
	if c.Decision != "" {
		if x.Status != "review" || c.Status != "review" {
			return x, errors.New("只能验收待验收事项")
		}
		switch c.Decision {
		case "accept":
			c.Status = "completed"
			x.CompletedAt = now
			changes = append(changes, "验收通过")
		case "reject":
			if c.Progress == "" {
				return x, errors.New("请在进度中填写退回原因")
			}
			c.Status = "in_progress"
			changes = append(changes, "验收退回")
		default:
			return x, errors.New("无效的验收操作")
		}
	} else if c.Status == "completed" || x.Status == "review" && c.Status != "review" {
		return x, errors.New("请使用验收通过或退回操作")
	}
	status, phase := c.Status, ""
	switch status {
	case "planned", "in_progress", "blocked", "completed":
	case "testing", "review":
		phase = status
		status = "in_progress"
	default:
		return x, errors.New("请核对排期状态")
	}
	if c.Status != x.Status || c.Progress != "" {
		x.ProgressAt = now
	} else if len(changes) == 0 {
		return x, errors.New("请填写进度或调整排期")
	}
	if c.Progress != "" {
		x.Progress = c.Progress
	}
	x.Requester = c.Requester
	x.MemberID = c.MemberID
	x.DueDate = c.DueDate
	x.Status = c.Status
	x.UpdatedAt = now
	_, err = tx.ExecContext(ctx, `UPDATE project_schedule SET requester=?,member_id=?,due_date=?,status=?,phase=?,progress=?,extensions=?,progress_at=?,completed_at=?,updated_at=? WHERE id=?`, x.Requester, x.MemberID, x.DueDate, status, phase, x.Progress, x.Extensions, x.ProgressAt, x.CompletedAt, now, x.ID)
	if err != nil {
		return x, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO schedule_events(schedule_id,status,progress,changes,reason,created_at) VALUES(?,?,?,?,?,?)", x.ID, x.Status, c.Progress, strings.Join(changes, " · "), c.Reason, now)
	if err != nil {
		return x, err
	}
	return x, tx.Commit()
}

// ScheduleReminderSent reports whether a reminder was already recorded for this schedule stage.
func (s *Store) ScheduleReminderSent(ctx context.Context, scheduleID, key string) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM schedule_reminders WHERE schedule_id=? AND reminder_key=?", scheduleID, key).Scan(&count)
	return count > 0, err
}

// RecordScheduleReminder stores a successfully delivered reminder exactly once.
func (s *Store) RecordScheduleReminder(ctx context.Context, scheduleID, key string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO schedule_reminders(schedule_id,reminder_key,sent_at) VALUES(?,?,?) ON CONFLICT(schedule_id,reminder_key) DO NOTHING", scheduleID, key, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}
