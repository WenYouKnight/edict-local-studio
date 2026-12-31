package store

import (
	"context"
	"errors"
	"time"
)

type ExecutionInput struct {
	ProjectID, Title, Description, Spec, Design, Layout string
}

// Execution checks the pinned task and invalidates previous evidence before writing.
func (s *Store) Execution(ctx context.Context, id, expected string, writing bool) (ExecutionInput, error) {
	var job ExecutionInput
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return job, err
	}
	defer tx.Rollback()
	var doc string
	var version int
	err = tx.QueryRowContext(ctx, `SELECT project_id,title,description,document_id,document_version FROM tasks
 WHERE id=? AND updated_at=? AND status='in_progress' AND project_id IN(SELECT id FROM projects WHERE archived_at IS NULL)`, id, expected).Scan(&job.ProjectID, &job.Title, &job.Description, &doc, &version)
	if err != nil {
		return job, errors.New("请刷新任务，确认项目有效且任务已开工")
	}
	if err = checkSpecification(ctx, tx, job.ProjectID, doc, version); err != nil {
		return job, err
	}
	d, err := loadDetails(ctx, tx, id)
	if err != nil {
		return job, err
	}
	if err = checkDesign(ctx, tx, job.ProjectID, d); err != nil {
		return job, err
	}
	const body = "SELECT body FROM document_versions WHERE document_id=? AND version=? AND status='confirmed'"
	if err = tx.QueryRowContext(ctx, body, doc, version).Scan(&job.Spec); err != nil {
		return job, err
	}
	if d.DesignID != "" {
		if err = tx.QueryRowContext(ctx, body, d.DesignID, d.DesignVersion).Scan(&job.Design); err != nil {
			return job, err
		}
	}
	if job.Layout, err = checkLayout(ctx, tx, job.ProjectID, doc, version, job.Title, job.Description); err != nil {
		return job, err
	}
	if job.Layout != "" {
		job.Design += "\n已确认的页面原型（仅按此布局实现）：" + job.Layout
	}
	if writing {
		if err = taskEvent(ctx, tx, id, "binding", "自动编码开始写入，原验收结果失效", 0, "", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return job, err
		}
	}
	return job, tx.Commit()
}
