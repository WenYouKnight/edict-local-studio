package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/google/uuid"
)

type backupTable struct{ name, filter string }

const taskFilter = "task_id IN (SELECT id FROM tasks WHERE project_id=?)"

// Order matters: parent rows must exist before their children.
var backupTables = []backupTable{
	{"agent_roles", "0 AND ? IS NOT NULL"},
	{"ticket_templates", "0 AND ? IS NOT NULL"},
	{"approval_history", "0 AND ? IS NOT NULL"},
	{"projects", "id=?"}, {"attachments", "project_id=?"}, {"project_folders", "project_id=?"}, {"documents", "project_id=?"},
	{"document_versions", "document_id IN (SELECT id FROM documents WHERE project_id=?)"},
	{"tasks", "project_id=?"}, {"task_details", taskFilter}, {"task_owners", taskFilter},
	{"flow_links", "project_id=?"},
	{"text_plans", taskFilter}, {"text_outputs", taskFilter},
	{"text_jobs", taskFilter}, {"text_attempts", taskFilter},
	{"task_document_bindings", taskFilter}, {"task_events", taskFilter}, {"flow_history", "project_id=?"},
	{"work_logs", "project_id=?"}, {"tickets", "project_id=?"},
	{"ticket_events", "ticket_id IN (SELECT id FROM tickets WHERE project_id=?)"}, {"weekly_reports", "project_id=?"},
}

type tableData struct {
	Columns []string
	Rows    [][]any
}
type snapshot struct {
	Version int
	Project string
	Tables  map[string]tableData
	Files   map[string][]byte `json:",omitempty"`
}
type envelope struct {
	SHA256 string
	Data   json.RawMessage
}

func (s *Store) Health(ctx context.Context) error {
	var check string
	if err := s.db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return errors.New("数据库完整性异常")
	}
	var n int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&n); err != nil {
		return err
	}
	if n != 0 {
		return errors.New("存在失效数据引用")
	}
	return nil
}

func (s *Store) Backup(ctx context.Context, project string) ([]byte, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	data := snapshot{Version: 2, Project: project, Tables: map[string]tableData{}, Files: map[string][]byte{}}
	var encodedSize int
	for _, table := range backupTables {
		query := "SELECT * FROM " + table.name
		var args []any
		if project != "" {
			query += " WHERE " + table.filter
			args = append(args, project)
		}
		rows, err := tx.QueryContext(ctx, query+" ORDER BY rowid", args...)
		if err != nil {
			return nil, err
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return nil, err
		}
		td := tableData{Columns: cols}
		for rows.Next() {
			values := make([]any, len(cols))
			dest := make([]any, len(cols))
			for i := range values {
				dest[i] = &values[i]
			}
			if err = rows.Scan(dest...); err != nil {
				rows.Close()
				return nil, err
			}
			if table.name == "attachments" {
				id := values[slices.Index(cols, "id")].(string)
				pid := values[slices.Index(cols, "project_id")].(string)
				idx := slices.Index(cols, "storage_path")
				path := values[idx].(string)
				values[idx] = ""
				if path != "" {
					content, e := s.attachmentBytes(pid, path, values[slices.Index(cols, "size")].(int64))
					if e != nil {
						rows.Close()
						return nil, fmt.Errorf("附件 %v 无法备份，请检查原件或重新添加: %w", values[slices.Index(cols, "name")], e)
					}
					data.Files[id] = content
					encodedSize += base64.StdEncoding.EncodedLen(len(content))
				}
			}
			for _, v := range values {
				if str, ok := v.(string); ok {
					encodedSize += len(str)
				}
			}
			if encodedSize > 256<<20 {
				rows.Close()
				return nil, errors.New("备份超过 256 MiB，请按项目分别导出")
			}
			td.Rows = append(td.Rows, values)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
		data.Tables[table.name] = td
	}
	if project != "" && len(data.Tables["projects"].Rows) != 1 {
		return nil, errors.New("未找到项目")
	}
	body, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if len(body)+85 > 256<<20 {
		return nil, errors.New("备份超过 256 MiB，请按项目分别导出")
	}
	return json.Marshal(envelope{fmt.Sprintf("%x", sha256.Sum256(body)), body})
}

func (s *Store) Restore(ctx context.Context, raw []byte, newName string) error {
	var box envelope
	var data snapshot
	invalid := errors.New("备份类型、版本、校验值或数据结构不正确")
	if json.Unmarshal(raw, &box) != nil || box.SHA256 != fmt.Sprintf("%x", sha256.Sum256(box.Data)) || json.Unmarshal(box.Data, &data) != nil || (data.Version != 1 && data.Version != 2) {
		return invalid
	}
	// 历史版本依次增加子任务、模板和附件。只接受完整的一代，拒绝任意缺表。
	missing := len(backupTables) - len(data.Tables)
	if data.Version == 1 {
		if len(data.Files) != 0 || (missing != 0 && missing != 1 && missing != 2 && missing != 4) {
			return invalid
		}
		for _, name := range []string{"attachments", "ticket_templates", "text_jobs", "text_attempts"}[:missing] {
			if _, ok := data.Tables[name]; ok {
				return invalid
			}
		}
	} else if missing != 0 {
		return invalid
	}
	var created []string
	defer func() {
		for _, path := range created {
			_ = os.Remove(path)
		}
	}()
	copyProject := newName != ""
	if (data.Project != "") != copyProject {
		return invalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if copyProject {
		newName, err = safeTitle(newName)
		if err != nil {
			return err
		}
		if len(data.Tables["projects"].Rows) != 1 {
			return invalid
		}
		if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM projects WHERE name=? COLLATE NOCASE", newName).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return errors.New("项目名称已存在，请更换名称")
		}
	}
	ids := map[string]string{}
	for _, table := range backupTables {
		td, ok := data.Tables[table.name]
		if !ok && ((missing >= 1 && table.name == "attachments") || (missing >= 2 && table.name == "ticket_templates") || (missing == 4 && (table.name == "text_jobs" || table.name == "text_attempts"))) {
			continue
		}
		if copyProject && (table.name == "agent_roles" || table.name == "approval_history" || table.name == "ticket_templates") && len(td.Rows) > 0 {
			return invalid
		}
		if !ok {
			return invalid
		}
		rows, err := tx.QueryContext(ctx, "SELECT * FROM "+table.name+" LIMIT 0")
		if err != nil {
			return err
		}
		columns, err := rows.Columns()
		rows.Close()
		if err != nil {
			return err
		}
		if len(columns) != len(td.Columns) {
			return invalid
		}
		// Use only live schema names for SQL; legacy projects may have a different column order.
		index := map[string]int{}
		for i, col := range td.Columns {
			index[col] = i
		}
		order := make([]int, len(columns))
		for i, col := range columns {
			pos, exists := index[col]
			if !exists {
				return invalid
			}
			order[i] = pos
		}
		query := "INSERT INTO " + table.name + " VALUES(" + strings.TrimSuffix(strings.Repeat("?,", len(columns)), ",") + ")"
		for _, row := range td.Rows {
			if len(row) != len(columns) {
				return invalid
			}
			args := make([]any, len(columns))
			for i, col := range columns {
				v := row[order[i]]
				if table.name == "text_attempts" && col == "state" && v == "执行中" {
					v = "已中断"
				}
				switch x := v.(type) {
				case nil, string:
				case float64:
					if x != float64(int64(x)) {
						return invalid
					}
					v = int64(x)
				default:
					return invalid
				}
				if copyProject {
					if col == "project_id" && v != data.Project {
						return invalid
					}
					switch {
					case col == "id" && (table.name == "flow_history" || table.name == "task_events"):
						v = nil
					case col == "id":
						old, ok := v.(string)
						if !ok || old == "" || ids[old] != "" {
							return invalid
						}
						if table.name == "projects" && old != data.Project {
							return invalid
						}
						ids[old] = uuid.NewString()
						v = ids[old]
					case strings.HasSuffix(col, "_id") && v != nil:
						old, ok := v.(string)
						// The source note may have been reassigned to a different project.
						if table.name == "tickets" && col == "log_id" && ids[old] == "" {
							v = nil
							break
						}
						if !ok || ids[old] == "" {
							return invalid
						}
						v = ids[old]
					case table.name == "projects" && col == "name":
						v = newName
					case table.name == "projects" && col == "archived_at":
						v = nil
					case col == "source_key" && v != nil:
						v = "import:" + uuid.NewString()
					case col == "scenario":
						var parts []string
						if json.Unmarshal([]byte(fmt.Sprint(v)), &parts) != nil || len(parts) < 2 {
							return invalid
						}
						for j := 1; j < len(parts); j++ {
							old, rev, ok := strings.Cut(parts[j], ":")
							if !ok || ids[old] == "" {
								return invalid
							}
							parts[j] = ids[old] + ":" + rev
						}
						var buf bytes.Buffer
						encoder := json.NewEncoder(&buf)
						encoder.SetEscapeHTML(false)
						if err := encoder.Encode(parts); err != nil {
							return err
						}
						encoded := bytes.TrimSpace(buf.Bytes())
						v = string(encoded)
					case col == "sources_json":
						var refs []ReportSource
						if json.Unmarshal([]byte(fmt.Sprint(v)), &refs) != nil {
							return invalid
						}
						for j := range refs {
							refs[j].ID = ids[refs[j].ID]
							refs[j].ProjectName = newName
						}
						encoded, err := json.Marshal(refs)
						if err != nil {
							return err
						}
						v = string(encoded)
					}
				}
				args[i] = v
			}
			if table.name == "attachments" {
				oldID, ok := row[index["id"]].(string)
				pid, valid := args[slices.Index(columns, "project_id")].(string)
				size, isNumber := args[slices.Index(columns, "size")].(int64)
				if !ok || !valid || !isNumber || size < 0 || size > 2<<20 {
					return invalid
				}
				// 旧版路径不代表本机文件授权。只使用包内原件，并保留缺失原件的提取文本。
				path := ""
				if content, exists := data.Files[oldID]; exists {
					if content == nil || int64(len(content)) != size {
						return invalid
					}
					path, err = s.WriteAttachmentFile(pid, content)
					if err != nil {
						return err
					}
					created = append(created, path)
					delete(data.Files, oldID)
				}
				args[slices.Index(columns, "storage_path")] = path
			}
			if _, err = tx.ExecContext(ctx, query, args...); err != nil {
				return fmt.Errorf("恢复 %s 失败: %w", table.name, err)
			}
		}
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return invalid
	}
	if len(data.Files) != 0 {
		return invalid
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	created = nil
	return nil
}
