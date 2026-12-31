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
)

var pageChange = regexp.MustCompile(`(?i)页面|界面|前端|布局|弹窗|表单|按钮|抽屉|导航栏|交互设计|样式|组件库|网页|\b(ui|ux|frontend|layout|css|vue|react)\b`)
var excludedPage = regexp.MustCompile(`(?i)(?:无需|不涉及|不修改|不改动?|不含|不做|无)(?:任何|现有|新增|修改)?(?:前端|页面|界面|布局|UI)+(?:改动|变更|开发|调整)?`)

// Frontend identifies a workspace explicitly associated with client code.
func (f Folder) Frontend() bool {
	role := strings.ToLower(strings.TrimSpace(f.Role))
	return strings.Contains(role, "前端") || strings.Contains(role, "全栈") || role == "frontend" || role == "web" || role == "fullstack"
}

type layoutPage struct {
	Title   string
	Layout  string
	Fields  []string
	Columns []string
	Actions []string
	Note    string
}

func validateLayout(body string) error {
	var model struct{ Pages []layoutPage }
	if len(body) > 64<<10 || json.Unmarshal([]byte(body), &model) != nil || len(model.Pages) < 1 || len(model.Pages) > 12 {
		return errors.New("原型格式无效，请重新生成")
	}
	for _, p := range model.Pages {
		if strings.TrimSpace(p.Title) == "" || (p.Layout != "table" && p.Layout != "form" && p.Layout != "cards") || len(p.Fields)+len(p.Columns) == 0 || len(p.Actions) == 0 || len(p.Fields)+len(p.Columns)+len(p.Actions) > 40 {
			return errors.New("请为每页提供布局、内容和操作")
		}
		for _, set := range [][]string{p.Fields, p.Columns, p.Actions} {
			for _, v := range set {
				if strings.TrimSpace(v) == "" {
					return errors.New("原型控件名称不能为空")
				}
			}
		}
	}
	return nil
}

// A layout is shared only by tasks using the exact same specification revision.
func checkLayout(ctx context.Context, tx *sql.Tx, project, doc string, version int, title, description string) (string, error) {
	var body, name string
	var latest int
	err := tx.QueryRowContext(ctx, `SELECT d.title,v.body,(SELECT MAX(version) FROM document_versions WHERE document_id=d.id)
 FROM documents d JOIN document_versions v ON d.id=v.document_id WHERE d.project_id=? AND d.id=? AND v.version=?`, project, doc, version).Scan(&name, &body, &latest)
	if err != nil {
		return "", err
	}
	if latest != version {
		return "", errors.New("需求已修订，请确认并重新绑定最新版本")
	}
	var layout, status string
	err = tx.QueryRowContext(ctx, `SELECT v.body,v.status FROM documents d JOIN document_versions v ON d.id=v.document_id
 WHERE d.project_id=? AND d.kind='页面原型' AND d.title=? ORDER BY d.created_at DESC,d.rowid DESC,v.version DESC LIMIT 1`, project, fmt.Sprintf("%s:v%d", doc, version)).Scan(&layout, &status)
	if errors.Is(err, sql.ErrNoRows) {
		if !pageChange.MatchString(excludedPage.ReplaceAllString(strings.Join([]string{name, body, title, description}, "\n"), "")) {
			return "", nil
		}
		return "", errors.New("涉及页面，请先生成并确认页面布局")
	}
	if err != nil {
		return "", err
	}
	if status != "confirmed" {
		return "", errors.New("请先确认最新页面布局")
	}
	if err = validateLayout(layout); err != nil {
		return "", err
	}
	rows, err := tx.QueryContext(ctx, "SELECT role FROM project_folders WHERE project_id=? AND active=1", project)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var f Folder
		if err = rows.Scan(&f.Role); err != nil {
			return "", err
		}
		if f.Frontend() {
			return layout, nil
		}
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	return "", errors.New("请关联前端项目，或将同仓目录用途设为全栈")
}

// Retire evidence in the same transaction that saves a changed design.
func invalidateLayout(ctx context.Context, tx *sql.Tx, d Document) error {
	if d.Kind != "页面原型" {
		return nil
	}
	const match = " WHERE project_id=? AND document_id || ':v' || document_version=? AND status!='done'"
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := tx.ExecContext(ctx, `INSERT INTO task_events(task_id,kind,detail,document_id,version,criterion,artifact,created_at)
 SELECT id,'binding','页面布局更新，需重新确认并验证',document_id,document_version,0,'',? FROM tasks`+match, now, d.ProjectID, d.Title)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE tasks SET updated_at=?,status=CASE WHEN status IN ('in_progress','review') THEN 'ready' ELSE status END`+match, now, d.ProjectID, d.Title)
	return err
}
