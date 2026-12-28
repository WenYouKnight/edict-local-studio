package store

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// TicketTemplate is a reusable, editable starting point for a manual ticket.
type TicketTemplate struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Department string `json:"department"`
	Criteria   string `json:"criteria"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

func validateTemplate(input *TicketTemplate) error {
	input.Name = strings.TrimSpace(input.Name)
	input.Title = strings.TrimSpace(input.Title)
	input.Department = strings.TrimSpace(input.Department)
	input.Criteria = strings.TrimSpace(input.Criteria)
	for _, field := range []struct {
		name     string
		text     string
		max      int
		required bool
	}{{"名称", input.Name, 80, true}, {"标题建议", input.Title, 200, false}, {"默认部门", input.Department, 80, false}, {"交付条件", input.Criteria, 4000, true}} {
		if field.required && field.text == "" {
			return errors.New("请填写模板" + field.name)
		}
		if len([]rune(field.text)) > field.max || strings.IndexFunc(field.text, unicode.IsControl) >= 0 {
			return errors.New("模板" + field.name + "长度无效或包含控制字符")
		}
	}
	return nil
}

// ListTicketTemplates returns locally saved templates in stable display order.
func (s *Store) ListTicketTemplates(ctx context.Context) ([]TicketTemplate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,name,title,department,criteria,created_at,updated_at FROM ticket_templates ORDER BY name COLLATE NOCASE,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []TicketTemplate{}
	for rows.Next() {
		var item TicketTemplate
		if err := rows.Scan(&item.ID, &item.Name, &item.Title, &item.Department, &item.Criteria, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// SaveTicketTemplate creates or updates a template while preserving its creation time.
func (s *Store) SaveTicketTemplate(ctx context.Context, input *TicketTemplate) error {
	if input == nil {
		return errors.New("模板不能为空")
	}
	if err := validateTemplate(input); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if input.ID == "" {
		input.ID = uuid.NewString()
		input.CreatedAt, input.UpdatedAt = now, now
		_, err := s.db.ExecContext(ctx, `INSERT INTO ticket_templates(id,name,title,department,criteria,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, input.ID, input.Name, input.Title, input.Department, input.Criteria, input.CreatedAt, input.UpdatedAt)
		return err
	}
	input.UpdatedAt = now
	result, err := s.db.ExecContext(ctx, `UPDATE ticket_templates SET name=?,title=?,department=?,criteria=?,updated_at=? WHERE id=?`, input.Name, input.Title, input.Department, input.Criteria, input.UpdatedAt, input.ID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return errors.New("模板不存在或已删除，请刷新")
	}
	return nil
}

// DeleteTicketTemplate removes a saved template without affecting existing tickets.
func (s *Store) DeleteTicketTemplate(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("模板 ID 不能为空")
	}
	result, err := s.db.ExecContext(ctx, "DELETE FROM ticket_templates WHERE id=?", id)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return errors.New("模板不存在或已删除，请刷新")
	}
	return nil
}
