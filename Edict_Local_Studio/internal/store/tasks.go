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

// Task is a tracked unit of project work.
type Task struct {
	ID               string            `json:"id"`
	ProjectID        string            `json:"projectId"`
	Title            string            `json:"title"`
	Description      string            `json:"description"`
	Status           string            `json:"status"`
	Details          TaskDetails       `json:"details"`
	DocumentID       string            `json:"documentId,omitempty"`
	DocumentVersion  int               `json:"documentVersion,omitempty"`
	DocumentBindings []DocumentBinding `json:"documentBindings,omitempty"`
	CreatedAt        string            `json:"createdAt"`
	UpdatedAt        string            `json:"updatedAt"`
}

// DocumentBinding records a specification version previously assigned to a task.
type DocumentBinding struct {
	DocumentID string `json:"documentId"`
	Title      string `json:"title"`
	Version    int    `json:"version"`
	BoundAt    string `json:"boundAt"`
}

// CreateTask creates a task in needs_info or ready state after verifying its specification.
func (s *Store) CreateTask(ctx context.Context, projectID, title, description, documentID string, documentVersion int) (Task, error) {
	title, err := safeTitle(title)
	if err != nil {
		return Task{}, err
	}
	projectID = strings.TrimSpace(projectID)
	documentID = strings.TrimSpace(documentID)
	if projectID == "" {
		return Task{}, errors.New("project id is required")
	}
	status := "needs_info"
	if documentID != "" {
		status = "ready"
	} else if documentVersion != 0 {
		return Task{}, errors.New("请选择规格文档")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	task := Task{ID: uuid.NewString(), ProjectID: projectID, Title: title, Description: strings.TrimSpace(description),
		Status: status, DocumentID: documentID, DocumentVersion: documentVersion, CreatedAt: now, UpdatedAt: now}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, fmt.Errorf("begin task creation: %w", err)
	}
	defer tx.Rollback()
	if documentID != "" {
		if err := checkSpecification(ctx, tx, projectID, documentID, documentVersion); err != nil {
			return Task{}, err
		}
	}
	_, err = tx.ExecContext(ctx,
		"INSERT INTO tasks(id, project_id, title, description, status, document_id, document_version, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)",
		task.ID, task.ProjectID, task.Title, task.Description, task.Status, nullableString(task.DocumentID),
		nullableInt(task.DocumentVersion), task.CreatedAt, task.UpdatedAt)
	if err != nil {
		return Task{}, fmt.Errorf("create task: %w", err)
	}
	if documentID != "" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO task_document_bindings(task_id, document_id, document_version, bound_at) VALUES(?, ?, ?, ?)", task.ID, documentID, documentVersion, now); err != nil {
			return Task{}, fmt.Errorf("record task specification binding: %w", err)
		}
	}
	if err := taskEvent(ctx, tx, task.ID, status, "创建任务", 0, "", now); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, fmt.Errorf("commit task creation: %w", err)
	}
	return task, nil
}

// ListTaskDocumentBindings returns the specification versions recorded for a task.
func (s *Store) ListTaskDocumentBindings(ctx context.Context, taskID string) ([]DocumentBinding, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.document_id, d.title, b.document_version, b.bound_at
FROM task_document_bindings b JOIN documents d ON d.id = b.document_id WHERE b.task_id = ? ORDER BY b.bound_at DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bindings := make([]DocumentBinding, 0)
	for rows.Next() {
		var binding DocumentBinding
		if err := rows.Scan(&binding.DocumentID, &binding.Title, &binding.Version, &binding.BoundAt); err != nil {
			return nil, err
		}
		bindings = append(bindings, binding)
	}
	return bindings, rows.Err()
}

// RebindTaskDocument switches a task to a confirmed specification version in the same project.
func (s *Store) RebindTaskDocument(ctx context.Context, taskID, documentID string, version int) (Task, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	var projectID string
	var status string
	if err := tx.QueryRowContext(ctx, "SELECT project_id,status FROM tasks WHERE id = ?", taskID).Scan(&projectID, &status); err != nil {
		return Task{}, err
	}
	if status == "done" {
		return Task{}, errors.New("已验收任务不可更换规格")
	}
	if err := checkSpecification(ctx, tx, projectID, documentID, version); err != nil {
		return Task{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if status != "blocked" {
		status = "ready"
	}
	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET document_id = ?, document_version = ?, updated_at = ?,status=? WHERE id = ?", documentID, version, now, status, taskID); err != nil {
		return Task{}, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO task_document_bindings(task_id, document_id, document_version, bound_at) VALUES(?, ?, ?, ?)", taskID, documentID, version, now); err != nil {
		return Task{}, err
	}
	if err := taskEvent(ctx, tx, taskID, "binding", "更换规格", 0, "", now); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	return s.getTask(ctx, taskID)
}

// ListTasks returns tasks for a project, newest first.
func (s *Store) ListTasks(ctx context.Context, projectID string) ([]Task, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, project_id, title, description, status, COALESCE(document_id, ''), COALESCE(document_version, 0), created_at, updated_at FROM tasks WHERE project_id = ? ORDER BY created_at DESC",
		projectID)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()
	tasks := make([]Task, 0)
	for rows.Next() {
		var task Task
		if err := rows.Scan(&task.ID, &task.ProjectID, &task.Title, &task.Description, &task.Status,
			&task.DocumentID, &task.DocumentVersion, &task.CreatedAt, &task.UpdatedAt); err != nil {
			return nil, fmt.Errorf("read task: %w", err)
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range tasks {
		tasks[i].Details, err = loadDetails(ctx, s.db, tasks[i].ID)
		if err != nil {
			return nil, err
		}
		tasks[i].DocumentBindings, err = s.ListTaskDocumentBindings(ctx, tasks[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return tasks, nil
}

// UpdateTaskStatus changes a task status through the permitted board transitions.
func (s *Store) UpdateTaskStatus(ctx context.Context, taskID, status string) (Task, error) {
	if strings.TrimSpace(taskID) == "" {
		return Task{}, errors.New("task id is required")
	}
	allowed := map[string][]string{
		"needs_info":  {"ready", "blocked"},
		"ready":       {"in_progress", "blocked"},
		"in_progress": {"review", "blocked", "ready"},
		"review":      {"done", "in_progress", "blocked"},
		"blocked":     {"ready", "in_progress"},
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	var task Task
	if err := tx.QueryRowContext(ctx, "SELECT status, project_id,title,description, COALESCE(document_id, ''), COALESCE(document_version, 0) FROM tasks WHERE id = ?", taskID).Scan(&task.Status, &task.ProjectID, &task.Title, &task.Description, &task.DocumentID, &task.DocumentVersion); err != nil {
		return Task{}, err
	}
	permitted := false
	for _, next := range allowed[task.Status] {
		if next == status {
			permitted = true
			break
		}
	}
	if !permitted {
		return Task{}, fmt.Errorf("transition from %q to %q is not allowed", task.Status, status)
	}
	if status == "ready" || status == "in_progress" || status == "done" || status == "review" {
		if err := checkSpecification(ctx, tx, task.ProjectID, task.DocumentID, task.DocumentVersion); err != nil {
			return Task{}, err
		}
	}
	if status == "in_progress" || status == "review" || status == "done" || status == "ready" && task.Status == "blocked" {
		d, err := loadDetails(ctx, tx, taskID)
		if err != nil {
			return Task{}, err
		}
		if d.Question != "" {
			return Task{}, errors.New("请先澄清：" + d.Question)
		}
		if err = checkDesign(ctx, tx, task.ProjectID, d); status != "ready" && err != nil {
			return Task{}, err
		}
	}
	if status == "in_progress" || status == "review" || status == "done" {
		if _, err := checkLayout(ctx, tx, task.ProjectID, task.DocumentID, task.DocumentVersion, task.Title, task.Description); err != nil {
			return Task{}, err
		}
	}
	if status == "done" {
		r, err := review(ctx, tx, taskID)
		if err != nil {
			return Task{}, err
		}
		if len(r.Criteria) == 0 {
			return Task{}, errors.New("缺少验收条目")
		}
		for i, result := range r.Results {
			if result != "pass" {
				return Task{}, fmt.Errorf("第 %d 项缺少本轮同一产物版本的通过证据", i+1)
			}
		}
	}
	now := time.Now()
	updatedAt := now.UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, "UPDATE tasks SET status = ?, updated_at = ? WHERE id = ?", status, updatedAt, taskID); err != nil {
		return Task{}, fmt.Errorf("update task status: %w", err)
	}
	if err := taskEvent(ctx, tx, taskID, status, "状态变更", 0, "", updatedAt); err != nil {
		return Task{}, err
	}
	if err := recordTaskMilestone(ctx, tx, taskID, status, now.Format("2006-01-02"), updatedAt); err != nil {
		return Task{}, fmt.Errorf("record task milestone: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	return s.getTask(ctx, taskID)
}

func checkSpecification(ctx context.Context, tx *sql.Tx, projectID, documentID string, version int) error {
	var kind, body string
	err := tx.QueryRowContext(ctx, `SELECT d.kind, v.body FROM documents d JOIN document_versions v ON v.document_id = d.id
 WHERE d.id = ? AND d.project_id = ? AND v.version = ? AND v.status = 'confirmed'`, documentID, projectID, version).Scan(&kind, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("请先绑定当前项目中已确认的需求规格或缺陷规格版本")
	}
	if err != nil {
		return err
	}
	if kind != "需求规格" && kind != "缺陷规格" {
		return errors.New("技术设计不能替代需求或缺陷规格")
	}
	return validateSpecification(kind, body)
}

func (s *Store) getTask(ctx context.Context, id string) (Task, error) {
	var task Task
	err := s.db.QueryRowContext(ctx,
		"SELECT id, project_id, title, description, status, COALESCE(document_id, ''), COALESCE(document_version, 0), created_at, updated_at FROM tasks WHERE id = ?",
		id).Scan(&task.ID, &task.ProjectID, &task.Title, &task.Description, &task.Status,
		&task.DocumentID, &task.DocumentVersion, &task.CreatedAt, &task.UpdatedAt)
	if err != nil {
		return Task{}, err
	}
	task.Details, err = loadDetails(ctx, s.db, id)
	if err != nil {
		return Task{}, err
	}
	task.DocumentBindings, err = s.ListTaskDocumentBindings(ctx, id)
	if err != nil {
		return Task{}, err
	}
	return task, nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableInt(value int) any {
	if value == 0 {
		return nil
	}
	return value
}
