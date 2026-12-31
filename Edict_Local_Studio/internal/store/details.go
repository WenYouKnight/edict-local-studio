package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

type TaskDetails struct {
	Department    string `json:"department"`
	Owner         string `json:"owner"`
	Priority      string `json:"priority"`
	Tags          string `json:"tags"`
	Due           string `json:"due"`
	Impact        string `json:"impact"`
	DesignID      string `json:"designId"`
	DesignVersion int    `json:"designVersion"`
	Question      string `json:"question"`
}

func loadDetails(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) (TaskDetails, error) {
	var d TaskDetails
	err := q.QueryRowContext(ctx, "SELECT priority,tags,due,impact,COALESCE(design_id,''),COALESCE(design_version,0),question FROM task_details WHERE task_id=?", id).Scan(&d.Priority, &d.Tags, &d.Due, &d.Impact, &d.DesignID, &d.DesignVersion, &d.Question)
	if errors.Is(err, sql.ErrNoRows) {
		d.Priority = "标准"
	} else if err != nil {
		return d, err
	}
	err = q.QueryRowContext(ctx, "SELECT department,owner FROM task_owners WHERE task_id=?", id).Scan(&d.Department, &d.Owner)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return d, err
}

func checkDesign(ctx context.Context, tx *sql.Tx, project string, d TaskDetails) error {
	if d.Question != "" {
		return errors.New("请先澄清：" + d.Question)
	}
	if d.Impact == "" {
		return errors.New("请先在任务详情确认改动范围及技术设计要求")
	}
	if d.DesignID == "" {
		if d.Impact == "design" {
			return errors.New("涉及架构、接口、数据或迁移，须绑定已确认的技术设计")
		}
		return nil
	}
	var body string
	err := tx.QueryRowContext(ctx, `SELECT v.body FROM documents d JOIN document_versions v ON d.id=v.document_id
 WHERE d.project_id=? AND d.id=? AND d.kind='技术设计' AND v.version=? AND v.status='confirmed'`, project, d.DesignID, d.DesignVersion).Scan(&body)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("请绑定本项目已确认的技术设计版本")
	}
	if err != nil {
		return err
	}
	return validateSpecification("技术设计", body)
}

func (s *Store) EditTask(ctx context.Context, id, expected, title, description string, d TaskDetails) error {
	title, err := safeTitle(title)
	if err != nil {
		return err
	}
	if d.Due != "" {
		if err = validDate(d.Due); err != nil {
			return err
		}
	}
	if d.Priority != "标准" && d.Priority != "高" && d.Priority != "低" {
		return errors.New("请核对优先级")
	}
	if d.Impact != "design" && d.Impact != "simple" && d.Impact != "" {
		return errors.New("请核对改动范围")
	}
	d.Question = strings.TrimSpace(d.Question)
	d.Owner = strings.TrimSpace(d.Owner)
	if d.DesignID == "" {
		d.DesignVersion = 0
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var project, status, updated, oldTitle, oldDescription string
	if err = tx.QueryRowContext(ctx, "SELECT project_id,status,updated_at,title,description FROM tasks WHERE id=?", id).Scan(&project, &status, &updated, &oldTitle, &oldDescription); err != nil {
		return err
	}
	if updated != expected || status == "done" {
		return errors.New("任务已更新或已验收，请刷新")
	}
	old, err := loadDetails(ctx, tx, id)
	if err != nil {
		return err
	}
	if d.DesignID != "" {
		if err = checkDesign(ctx, tx, project, TaskDetails{Impact: "design", DesignID: d.DesignID, DesignVersion: d.DesignVersion}); err != nil {
			return err
		}
	}
	now := time.Now()
	stamp := now.UTC().Format(time.RFC3339Nano)
	reassigned := d.Department != old.Department || d.Owner != old.Owner
	if reassigned {
		if err = validateOwner(d.Department, d.Owner); err != nil {
			return err
		}
		if status == "blocked" {
			return errors.New("请先解除阻塞，再派发任务")
		}
		var doc string
		var version int
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE(document_id,''),COALESCE(document_version,0) FROM tasks WHERE id=?", id).Scan(&doc, &version); err != nil {
			return err
		}
		if err = checkSpecification(ctx, tx, project, doc, version); err != nil {
			return err
		}
		if err = checkDesign(ctx, tx, project, d); err != nil {
			return err
		}
		if _, err = checkLayout(ctx, tx, project, doc, version, title, description); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO task_owners(task_id,department,owner) VALUES(?,?,?) ON CONFLICT(task_id) DO UPDATE SET department=excluded.department,owner=excluded.owner", id, d.Department, d.Owner)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO task_details(task_id,priority,tags,due,impact,design_id,design_version,question) VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(task_id) DO UPDATE SET priority=excluded.priority,tags=excluded.tags,due=excluded.due,impact=excluded.impact,design_id=excluded.design_id,design_version=excluded.design_version,question=excluded.question`, id, d.Priority, d.Tags, d.Due, d.Impact, nullableString(d.DesignID), nullableInt(d.DesignVersion), d.Question)
	if err != nil {
		return err
	}
	next := status
	kind := "edit"
	if reassigned || old.DesignID != d.DesignID || old.DesignVersion != d.DesignVersion || old.Impact != d.Impact || oldTitle != title || oldDescription != description || old.Question != d.Question {
		kind = "binding"
		if status == "in_progress" || status == "review" {
			next = "ready"
		}
	}
	if d.Question != "" {
		next = "blocked"
	}
	_, err = tx.ExecContext(ctx, "UPDATE tasks SET title=?,description=?,status=?,updated_at=? WHERE id=?", title, description, next, stamp, id)
	if err != nil {
		return err
	}
	msg := "更新任务资料"
	if reassigned {
		msg = "派发 · " + d.Department + " / " + d.Owner
	}
	if d.Impact == "simple" {
		msg += " · 常规改动"
	}
	if d.Impact == "design" {
		msg += " · 需设计"
	}
	if d.DesignID != "" {
		var name string
		if err = tx.QueryRowContext(ctx, "SELECT title FROM documents WHERE id=?", d.DesignID).Scan(&name); err != nil {
			return err
		}
		msg += fmt.Sprintf(" · %s v%d", name, d.DesignVersion)
	}
	if d.Question != "" {
		msg += " · 待澄清：" + d.Question
	}
	if err = taskEvent(ctx, tx, id, kind, msg, 0, "", stamp); err != nil {
		return err
	}
	if next != status {
		if err = taskEvent(ctx, tx, id, next, "任务范围或待决问题变更", 0, "", stamp); err != nil {
			return err
		}
		if err = recordTaskMilestone(ctx, tx, id, next, now.Format("2006-01-02"), stamp); err != nil {
			return err
		}
	}
	return tx.Commit()
}
