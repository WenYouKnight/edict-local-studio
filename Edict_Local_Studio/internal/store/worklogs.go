package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// WorkLog is a user note or a task milestone used by weekly reports.
type WorkLog struct {
	ID          string `json:"id"`
	ProjectID   string `json:"projectId,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	TaskID      string `json:"taskId,omitempty"`
	Category    string `json:"category"`
	Summary     string `json:"summary"`
	HappenedOn  string `json:"happenedOn"`
	Source      string `json:"source"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// ReportSource is a safe, human-readable reference retained with a report.
type ReportSource struct {
	ID          string `json:"id"`
	ProjectName string `json:"projectName,omitempty"`
	Category    string `json:"category"`
	Summary     string `json:"summary"`
	HappenedOn  string `json:"happenedOn"`
}

// ReportSections contains editable weekly report content.
type ReportSections struct {
	Completed     string `json:"completed"`
	Ongoing       string `json:"ongoing"`
	Risks         string `json:"risks"`
	Miscellaneous string `json:"miscellaneous"`
	NextWeek      string `json:"nextWeek"`
}

// WeeklyReport is an editable report draft with source references.
type WeeklyReport struct {
	ID          string         `json:"id"`
	ProjectID   string         `json:"projectId,omitempty"`
	ProjectName string         `json:"projectName,omitempty"`
	StartDate   string         `json:"startDate"`
	EndDate     string         `json:"endDate"`
	Sections    ReportSections `json:"sections"`
	Sources     []ReportSource `json:"sources"`
	CreatedAt   string         `json:"createdAt"`
	UpdatedAt   string         `json:"updatedAt"`
}

func validLogCategory(category string) bool {
	switch category {
	case "meeting", "support", "other":
		return true
	default:
		return false
	}
}

func validDate(value string) error {
	if _, err := time.Parse("2006-01-02", value); err != nil {
		return errors.New("日期格式应为 YYYY-MM-DD")
	}
	return nil
}

// CreateWorkLog saves a user-authored note, which may be unrelated to a project.
func (s *Store) CreateWorkLog(ctx context.Context, projectID, category, summary, happenedOn string) (WorkLog, error) {
	category = strings.TrimSpace(category)
	summary = strings.TrimSpace(summary)
	if !validLogCategory(category) || summary == "" {
		return WorkLog{}, errors.New("请选择记录类型并填写工作内容")
	}
	if err := validDate(happenedOn); err != nil {
		return WorkLog{}, err
	}
	projectID = strings.TrimSpace(projectID)
	now := time.Now().UTC().Format(time.RFC3339)
	entry := WorkLog{ID: uuid.NewString(), ProjectID: projectID, Category: category, Summary: summary,
		HappenedOn: happenedOn, Source: "manual", CreatedAt: now, UpdatedAt: now}
	_, err := s.db.ExecContext(ctx, `INSERT INTO work_logs(id, project_id, category, summary, happened_on, source, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, 'manual', ?, ?)`, entry.ID, nullableString(projectID), category, summary, happenedOn, now, now)
	if err != nil {
		return WorkLog{}, fmt.Errorf("保存工作记录失败: %w", err)
	}
	return entry, nil
}

// UpdateWorkLog edits a manual note while keeping automatic milestones read-only.
func (s *Store) UpdateWorkLog(ctx context.Context, id, projectID, category, summary, happenedOn string) (WorkLog, error) {
	category = strings.TrimSpace(category)
	summary = strings.TrimSpace(summary)
	if !validLogCategory(category) || summary == "" {
		return WorkLog{}, errors.New("请选择记录类型并填写工作内容")
	}
	if err := validDate(happenedOn); err != nil {
		return WorkLog{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	result, err := s.db.ExecContext(ctx, `UPDATE work_logs SET project_id = ?, category = ?, summary = ?, happened_on = ?, updated_at = ?
WHERE id = ? AND source = 'manual'`, nullableString(strings.TrimSpace(projectID)), category, summary, happenedOn, now, id)
	if err != nil {
		return WorkLog{}, fmt.Errorf("更新工作记录失败: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return WorkLog{}, err
	}
	if changed == 0 {
		return WorkLog{}, sql.ErrNoRows
	}
	return s.getWorkLog(ctx, id)
}

// ListWorkLogs returns records in an inclusive date range. Empty projectID includes every project and miscellaneous notes.
func (s *Store) ListWorkLogs(ctx context.Context, startDate, endDate, projectID string) ([]WorkLog, error) {
	if err := validDate(startDate); err != nil {
		return nil, err
	}
	if err := validDate(endDate); err != nil {
		return nil, err
	}
	if endDate < startDate {
		return nil, errors.New("结束日期不能早于开始日期")
	}
	query := `SELECT w.id, COALESCE(w.project_id, ''), COALESCE(p.name, ''), COALESCE(w.task_id, ''), w.category, w.summary, w.happened_on, w.source, w.created_at, w.updated_at
FROM work_logs w LEFT JOIN projects p ON p.id = w.project_id WHERE w.happened_on BETWEEN ? AND ?`
	args := []any{startDate, endDate}
	if strings.TrimSpace(projectID) != "" {
		query += " AND w.project_id = ?"
		args = append(args, strings.TrimSpace(projectID))
	}
	query += " ORDER BY w.happened_on DESC, w.created_at DESC"
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("读取工作记录失败: %w", err)
	}
	defer rows.Close()
	entries := make([]WorkLog, 0)
	for rows.Next() {
		var entry WorkLog
		if err := rows.Scan(&entry.ID, &entry.ProjectID, &entry.ProjectName, &entry.TaskID, &entry.Category, &entry.Summary, &entry.HappenedOn, &entry.Source, &entry.CreatedAt, &entry.UpdatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *Store) getWorkLog(ctx context.Context, id string) (WorkLog, error) {
	var entry WorkLog
	err := s.db.QueryRowContext(ctx, `SELECT w.id, COALESCE(w.project_id, ''), COALESCE(p.name, ''), COALESCE(w.task_id, ''), w.category, w.summary, w.happened_on, w.source, w.created_at, w.updated_at
FROM work_logs w LEFT JOIN projects p ON p.id = w.project_id WHERE w.id = ?`, id).
		Scan(&entry.ID, &entry.ProjectID, &entry.ProjectName, &entry.TaskID, &entry.Category, &entry.Summary, &entry.HappenedOn, &entry.Source, &entry.CreatedAt, &entry.UpdatedAt)
	return entry, err
}

func recordTaskMilestone(ctx context.Context, tx *sql.Tx, taskID, status, happenedOn, updatedAt string) error {
	category, description := "", ""
	switch status {
	case "in_progress":
		category, description = "progress", "开始处理"
	case "review":
		category, description = "progress", "提交验收"
	case "blocked":
		category, description = "risk", "进入阻塞"
	case "done":
		category, description = "delivery", "验收完成"
	default:
		return nil
	}
	var projectID, title string
	if err := tx.QueryRowContext(ctx, "SELECT project_id, title FROM tasks WHERE id = ?", taskID).Scan(&projectID, &title); err != nil {
		return err
	}
	entryID := uuid.NewString()
	_, err := tx.ExecContext(ctx, `INSERT INTO work_logs(id, project_id, task_id, category, summary, happened_on, source, source_key, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, 'task', ?, ?, ?) ON CONFLICT(source_key) DO NOTHING`, entryID, projectID, taskID, category, "任务「"+title+"」"+description, happenedOn, taskID+":"+status+":"+updatedAt, updatedAt, updatedAt)
	return err
}

// GenerateWeeklyReport creates an editable report draft from source records.
func (s *Store) GenerateWeeklyReport(ctx context.Context, startDate, endDate, projectID string) (WeeklyReport, error) {
	entries, err := s.ListWorkLogs(ctx, startDate, endDate, projectID)
	if err != nil {
		return WeeklyReport{}, err
	}
	sections := ReportSections{}
	sources := make([]ReportSource, 0, len(entries))
	var completed, ongoing, risks, miscellaneous []string
	for _, entry := range entries {
		sources = append(sources, ReportSource{ID: entry.ID, ProjectName: entry.ProjectName, Category: entry.Category, Summary: entry.Summary, HappenedOn: entry.HappenedOn})
		line := entry.Summary
		if entry.ProjectName != "" {
			line = "【" + entry.ProjectName + "】" + line
		}
		switch entry.Category {
		case "delivery":
			completed = append(completed, line)
		case "progress":
			ongoing = append(ongoing, line)
		case "risk":
			risks = append(risks, line)
		default:
			miscellaneous = append(miscellaneous, line)
		}
	}
	sections.Completed = strings.Join(completed, "\n")
	sections.Ongoing = strings.Join(ongoing, "\n")
	sections.Risks = strings.Join(risks, "\n")
	sections.Miscellaneous = strings.Join(miscellaneous, "\n")
	return s.createWeeklyReport(ctx, startDate, endDate, projectID, sections, sources)
}

func (s *Store) createWeeklyReport(ctx context.Context, startDate, endDate, projectID string, sections ReportSections, sources []ReportSource) (WeeklyReport, error) {
	sourcesJSON, err := json.Marshal(sources)
	if err != nil {
		return WeeklyReport{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	report := WeeklyReport{ID: uuid.NewString(), ProjectID: projectID, StartDate: startDate, EndDate: endDate, Sections: sections, Sources: sources, CreatedAt: now, UpdatedAt: now}
	_, err = s.db.ExecContext(ctx, `INSERT INTO weekly_reports(id, project_id, start_date, end_date, completed, ongoing, risks, miscellaneous, next_week, sources_json, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, report.ID, nullableString(projectID), startDate, endDate, sections.Completed, sections.Ongoing, sections.Risks, sections.Miscellaneous, sections.NextWeek, string(sourcesJSON), now, now)
	return report, err
}

// ListWeeklyReports returns saved drafts, newest period first.
func (s *Store) ListWeeklyReports(ctx context.Context) ([]WeeklyReport, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id, COALESCE(r.project_id, ''), COALESCE(p.name, ''), r.start_date, r.end_date, r.completed, r.ongoing, r.risks, r.miscellaneous, r.next_week, r.sources_json, r.created_at, r.updated_at
FROM weekly_reports r LEFT JOIN projects p ON p.id = r.project_id ORDER BY r.start_date DESC, r.created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reports := make([]WeeklyReport, 0)
	for rows.Next() {
		var report WeeklyReport
		var sourcesJSON string
		if err := rows.Scan(&report.ID, &report.ProjectID, &report.ProjectName, &report.StartDate, &report.EndDate, &report.Sections.Completed, &report.Sections.Ongoing, &report.Sections.Risks, &report.Sections.Miscellaneous, &report.Sections.NextWeek, &sourcesJSON, &report.CreatedAt, &report.UpdatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(sourcesJSON), &report.Sources); err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, rows.Err()
}

// UpdateWeeklyReport saves user edits without changing the source references.
func (s *Store) UpdateWeeklyReport(ctx context.Context, id string, sections ReportSections) (WeeklyReport, error) {
	result, err := s.db.ExecContext(ctx, `UPDATE weekly_reports SET completed = ?, ongoing = ?, risks = ?, miscellaneous = ?, next_week = ?, updated_at = ? WHERE id = ?`,
		sections.Completed, sections.Ongoing, sections.Risks, sections.Miscellaneous, sections.NextWeek, time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return WeeklyReport{}, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return WeeklyReport{}, err
	}
	if changed == 0 {
		return WeeklyReport{}, sql.ErrNoRows
	}
	reports, err := s.ListWeeklyReports(ctx)
	if err != nil {
		return WeeklyReport{}, err
	}
	for _, report := range reports {
		if report.ID == id {
			return report, nil
		}
	}
	return WeeklyReport{}, sql.ErrNoRows
}

// Paths may contain spaces. Hide the remainder of the line up to a sentence boundary.
var reportPath = regexp.MustCompile(`(?i)https?://[^\s，。；]+|(?:file:/+|[a-z]:[\\/]|\\\\|//[^/\s]+/)[^\r\n。；]*`)

func portableText(text string) string {
	return reportPath.ReplaceAllStringFunc(text, func(match string) string {
		if strings.HasPrefix(strings.ToLower(match), "http") {
			return match
		}
		return "【本机路径已隐藏】"
	})
}

// ExportWeeklyReportMarkdown exports the edited draft. Sources remain in the app.
func (s *Store) ExportWeeklyReportMarkdown(ctx context.Context, id string) (string, error) {
	reports, err := s.ListWeeklyReports(ctx)
	if err != nil {
		return "", err
	}
	var report WeeklyReport
	for _, candidate := range reports {
		if candidate.ID == id {
			report = candidate
			break
		}
	}
	if report.ID == "" {
		return "", sql.ErrNoRows
	}
	title := "跨项目"
	if report.ProjectName != "" {
		title = report.ProjectName
	}
	var output strings.Builder
	fmt.Fprintf(&output, "# %s 周报（%s 至 %s）\n\n", portableText(title), report.StartDate, report.EndDate)
	sections := []struct{ title, body string }{
		{"本周完成", report.Sections.Completed},
		{"进行中", report.Sections.Ongoing},
		{"风险与阻塞", report.Sections.Risks},
		{"会议与杂项", report.Sections.Miscellaneous},
		{"下周计划", report.Sections.NextWeek},
	}
	for _, section := range sections {
		fmt.Fprintf(&output, "## %s\n\n", section.title)
		if strings.TrimSpace(section.body) == "" {
			output.WriteString("待补充\n\n")
		} else {
			output.WriteString(portableText(strings.TrimSpace(section.body)) + "\n\n")
		}
	}
	return output.String(), nil
}
