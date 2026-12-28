package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

type Ticket struct {
	ID         string   `json:"id"`
	LogID      string   `json:"logId"`
	Title      string   `json:"title"`
	Criteria   string   `json:"criteria"`
	Department string   `json:"department"`
	Owner      string   `json:"owner"`
	Status     string   `json:"status"`
	Revision   int      `json:"revision"`
	History    []string `json:"history"`
}

func validateOwner(department, owner string) error {
	department = strings.TrimSpace(department)
	if department == "" || len([]rune(department)) > 80 || strings.IndexFunc(department, unicode.IsControl) >= 0 {
		return errors.New("请填写有效的部门名称（最多 80 个字符且不能包含控制字符）")
	}
	if strings.TrimSpace(owner) == "" || strings.IndexFunc(owner, unicode.IsControl) >= 0 {
		return errors.New("请填写负责人")
	}
	return nil
}

func (s *Store) ListTickets(ctx context.Context) ([]Ticket, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,COALESCE(t.log_id,''),t.title,t.criteria,t.department,t.owner,t.status,t.revision,e.created_at,e.summary
 FROM tickets t JOIN ticket_events e ON e.ticket_id=t.id ORDER BY t.updated_at DESC,t.id,e.revision DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tickets := []Ticket{}
	for rows.Next() {
		var t Ticket
		var stamp, summary string
		if err = rows.Scan(&t.ID, &t.LogID, &t.Title, &t.Criteria, &t.Department, &t.Owner, &t.Status, &t.Revision, &stamp, &summary); err != nil {
			return nil, err
		}
		if len(tickets) == 0 || tickets[len(tickets)-1].ID != t.ID {
			tickets = append(tickets, t)
		}
		last := &tickets[len(tickets)-1]
		at, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			return nil, err
		}
		last.History = append(last.History, at.Local().Format("2006-01-02 15:04")+" · "+summary)
	}
	return tickets, rows.Err()
}

// SaveTicket records manual work only. It never starts a provider or grants workspace access.
func (s *Store) SaveTicket(ctx context.Context, input Ticket, action, note string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now()
	stamp := now.UTC().Format(time.RFC3339Nano)
	note = strings.TrimSpace(note)
	var t Ticket
	var project sql.NullString
	if action == "创建" {
		t.ID = uuid.NewString()
		t.Title, err = safeTitle(input.Title)
		if err != nil {
			return err
		}
		t.Criteria = strings.TrimSpace(input.Criteria)
		if t.Criteria == "" {
			return errors.New("请填写验收条件")
		}
		t.LogID = input.LogID
		if t.LogID != "" {
			err = tx.QueryRowContext(ctx, "SELECT project_id FROM work_logs WHERE id=? AND source='manual'", t.LogID).Scan(&project)
			if errors.Is(err, sql.ErrNoRows) {
				return errors.New("只能从手动工作记录创建工单")
			}
			if err != nil {
				return err
			}
		}
	} else {
		err = tx.QueryRowContext(ctx, "SELECT title,department,owner,status,revision,project_id FROM tickets WHERE id=?", input.ID).Scan(&t.Title, &t.Department, &t.Owner, &t.Status, &t.Revision, &project)
		if err != nil {
			return err
		}
		t.ID = input.ID
		if t.Revision != input.Revision || t.Status == "已取消" || t.Status == "已验收" {
			return errors.New("工单已更新或结束，请刷新")
		}
	}
	category := "progress"
	switch action {
	case "创建", "改派":
		department := strings.TrimSpace(input.Department)
		owner := strings.TrimSpace(input.Owner)
		if err = validateOwner(department, owner); err != nil {
			return err
		}
		if t.Owner == owner && t.Department == department {
			return errors.New("请更换部门或负责人")
		}
		t.Department, t.Owner, t.Status = department, owner, "待处理"
	case "开始":
		if t.Status != "待处理" && t.Status != "已暂停" {
			return errors.New("当前无法开始")
		}
		t.Status = "处理中"
	case "暂停", "提交":
		if t.Status != "处理中" || note == "" {
			return errors.New("请在处理中填写暂停原因或交付结果")
		}
		t.Status = "待验收"
		if action == "暂停" {
			t.Status, category = "已暂停", "risk"
		}
	case "验收", "退回":
		if t.Status != "待验收" {
			return errors.New("请先提交结果")
		}
		t.Status, category = "已验收", "delivery"
		if action == "退回" {
			if note == "" {
				return errors.New("请填写退回原因")
			}
			t.Status, category = "待处理", "risk"
		}
	case "取消":
		t.Status = "已取消"
		category = ""
	default:
		return errors.New("无效工单操作")
	}
	t.Revision++
	if action == "创建" {
		_, err = tx.ExecContext(ctx, `INSERT INTO tickets(id,log_id,project_id,title,criteria,department,owner,status,revision,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, t.ID, nullableString(t.LogID), project, t.Title, t.Criteria, t.Department, t.Owner, t.Status, t.Revision, stamp)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE tickets SET department=?,owner=?,status=?,revision=?,updated_at=? WHERE id=?`, t.Department, t.Owner, t.Status, t.Revision, stamp, t.ID)
	}
	if err != nil {
		return err
	}
	summary := action + " · " + t.Department + " / " + t.Owner + " · " + t.Status
	if note != "" {
		summary += " · " + note
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO ticket_events(ticket_id,revision,summary,created_at) VALUES(?,?,?,?)", t.ID, t.Revision, summary, stamp)
	if err != nil {
		return err
	}
	if category != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO work_logs(id,project_id,category,summary,happened_on,source,source_key,created_at,updated_at) VALUES(?,?,?,?,?,'ticket',?,?,?)`, uuid.NewString(), project, category, "工单「"+t.Title+"」"+summary, now.Format("2006-01-02"), fmt.Sprintf("ticket:%s:%d", t.ID, t.Revision), stamp, stamp)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
