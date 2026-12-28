package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

type TaskEvent struct {
	Kind       string `json:"kind"`
	Detail     string `json:"detail"`
	DocumentID string `json:"documentId"`
	Version    int    `json:"version"`
	Criterion  int    `json:"criterion"`
	Artifact   string `json:"artifact"`
	CreatedAt  string `json:"createdAt"`
}

type Review struct {
	Commands []string    `json:"commands"`
	Criteria []string    `json:"criteria"`
	Results  []string    `json:"results"`
	History  []TaskEvent `json:"history"`
	Artifact string      `json:"artifact"`
}

func taskEvent(ctx context.Context, tx *sql.Tx, id, kind, detail string, index int, artifact, now string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO task_events(task_id,kind,detail,document_id,version,criterion,artifact,created_at)
 SELECT id,?,?,document_id,document_version,?,?,? FROM tasks WHERE id=?`, kind, detail, index, artifact, now, id)
	return err
}

func review(ctx context.Context, tx *sql.Tx, id string) (Review, error) {
	r := Review{Criteria: []string{}, Results: []string{}, History: []TaskEvent{}}
	var doc, body, kind string
	var version int
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(t.document_id,''),COALESCE(t.document_version,0),COALESCE(v.body,''),COALESCE(d.kind,'')
 FROM tasks t LEFT JOIN documents d ON t.document_id=d.id LEFT JOIN document_versions v ON d.id=v.document_id AND v.version=t.document_version WHERE t.id=?`, id).Scan(&doc, &version, &body, &kind)
	if err != nil {
		return r, err
	}
	heading := "验收标准"
	if kind == "缺陷规格" {
		heading = "回归验证方式"
	}
	inside := false
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			inside = sectionName(line) == heading
			continue
		}
		if inside && line != "" {
			r.Criteria = append(r.Criteria, line)
		}
	}
	r.Results = make([]string, len(r.Criteria))
	r.Commands = make([]string, len(r.Criteria))
	configured := make([]bool, len(r.Criteria))
	rows, err := tx.QueryContext(ctx, `SELECT kind,detail,COALESCE(document_id,''),COALESCE(version,0),criterion,artifact,created_at FROM task_events WHERE task_id=? ORDER BY id DESC`, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	current := true
	for rows.Next() {
		var event TaskEvent
		if err = rows.Scan(&event.Kind, &event.Detail, &event.DocumentID, &event.Version, &event.Criterion, &event.Artifact, &event.CreatedAt); err != nil {
			return r, err
		}
		r.History = append(r.History, event)
		if event.Kind == "in_progress" || event.Kind == "binding" {
			current = false
		}
		if event.DocumentID != doc || event.Version != version || event.Criterion < 1 || event.Criterion > len(r.Results) {
			continue
		}
		i := event.Criterion - 1
		if event.Kind == "test_command" && !configured[i] {
			r.Commands[i] = event.Detail
			configured[i] = true
		}
		if !current || (event.Kind != "pass" && event.Kind != "fail") {
			continue
		}
		if r.Artifact == "" {
			r.Artifact = event.Artifact
		}
		if event.Artifact != r.Artifact {
			current = false
			continue
		}
		if r.Results[event.Criterion-1] == "" {
			r.Results[event.Criterion-1] = event.Kind
		}
	}
	return r, rows.Err()
}

func (s *Store) TaskReview(ctx context.Context, id string) (Review, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Review{}, err
	}
	defer tx.Rollback()
	return review(ctx, tx, id)
}

// SetTestCommand records a proposed command without executing it or changing evidence.
func (s *Store) SetTestCommand(ctx context.Context, id, expected string, index int, command string) error {
	command = strings.TrimSpace(command)
	if strings.ContainsAny(command, "\r\n\x00") || len([]rune(command)) > 2000 {
		return errors.New("测试命令限单行 2000 字以内")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, `UPDATE tasks SET updated_at=? WHERE id=? AND updated_at=? AND status IN ('in_progress','review') AND project_id IN (SELECT id FROM projects WHERE archived_at IS NULL)`, stamp, id, expected)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("任务已变化或尚未开工，请刷新后核对")
	}
	r, err := review(ctx, tx, id)
	if err != nil {
		return err
	}
	if index < 1 || index > len(r.Criteria) {
		return errors.New("无效验收条目")
	}
	if err = taskEvent(ctx, tx, id, "test_command", command, index, "", stamp); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RecordVerification(ctx context.Context, id, expected string, index int, artifact, detail string, passed bool) error {
	artifact, detail = strings.TrimSpace(artifact), strings.TrimSpace(detail)
	if artifact == "" || detail == "" {
		return errors.New("请填写产物版本与实际验证说明")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var project, title, status, updated string
	if err = tx.QueryRowContext(ctx, "SELECT project_id,title,status,updated_at FROM tasks WHERE id=?", id).Scan(&project, &title, &status, &updated); err != nil {
		return err
	}
	if updated != expected || status != "in_progress" && status != "review" {
		return errors.New("任务已变化或尚未开工，请刷新后核对")
	}
	r, err := review(ctx, tx, id)
	if err != nil {
		return err
	}
	if index < 1 || index > len(r.Criteria) {
		return errors.New("无效验收条目")
	}
	now := time.Now()
	stamp := now.UTC().Format(time.RFC3339Nano)
	result, category, label := "fail", "risk", "未通过"
	if passed {
		result, category, label = "pass", "progress", "通过"
	}
	if command := r.Commands[index-1]; command != "" {
		detail += "\n当时配置（系统未执行） · " + command
	}
	if err = taskEvent(ctx, tx, id, result, detail, index, artifact, stamp); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE tasks SET updated_at=? WHERE id=?", stamp, id); err != nil {
		return err
	}
	summary := fmt.Sprintf("任务「%s」第 %d 项手动验证%s", title, index, label)
	_, err = tx.ExecContext(ctx, `INSERT INTO work_logs(id,project_id,task_id,category,summary,happened_on,source,source_key,created_at,updated_at) VALUES(?,?,?,?,?,?,'task',?,?,?)`, uuid.NewString(), project, id, category, summary, now.Format("2006-01-02"), id+":verify:"+stamp, stamp, stamp)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// RecordAutomatedTest records an automated test run in the task timeline.
// It never changes acceptance criteria or task status. Manual verification remains required.
func (s *Store) RecordAutomatedTest(ctx context.Context, id, expected, detail string, passed bool) error {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return errors.New("自动测试报告为空")
	}
	if len([]rune(detail)) > 200000 {
		detail = string([]rune(detail)[:200000]) + "\n（报告已截断）"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var updated, status string
	if err = tx.QueryRowContext(ctx, "SELECT updated_at,status FROM tasks WHERE id=?", id).Scan(&updated, &status); err != nil {
		return err
	}
	if updated != expected || (status != "in_progress" && status != "review") {
		return errors.New("任务已变化或尚未开工，请刷新后核对")
	}
	kind := "test_result_fail"
	if passed {
		kind = "test_result_pass"
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if err = taskEvent(ctx, tx, id, kind, detail, 0, "", stamp); err != nil {
		return err
	}
	return tx.Commit()
}
