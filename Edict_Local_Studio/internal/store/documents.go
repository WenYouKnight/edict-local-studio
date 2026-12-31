package store

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Document represents a draft or a confirmed immutable specification revision.
type Document struct {
	ID          string `json:"id"`
	ProjectID   string `json:"projectId"`
	Title       string `json:"title"`
	Kind        string `json:"kind"`
	Body        string `json:"body"`
	Status      string `json:"status"`
	Version     int    `json:"version"`
	CreatedAt   string `json:"createdAt"`
	ConfirmedAt string `json:"confirmedAt,omitempty"`
}

// CreateDocument stores a draft that cannot be used to start implementation.
func (s *Store) CreateDocument(ctx context.Context, projectID, title, kind, body string) (Document, error) {
	title, err := safeTitle(title)
	if err != nil {
		return Document{}, err
	}
	projectID = strings.TrimSpace(projectID)
	kind = strings.TrimSpace(kind)
	body = strings.TrimSpace(body)
	if projectID == "" || kind == "" || body == "" {
		return Document{}, errors.New("project, document type, and content are required")
	}
	if kind == "页面原型" {
		if err = validateLayout(body); err != nil {
			return Document{}, err
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	document := Document{ID: uuid.NewString(), ProjectID: projectID, Title: title, Kind: kind, Body: body,
		Status: "draft", Version: 1, CreatedAt: now}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Document{}, fmt.Errorf("begin document transaction: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO documents(id, project_id, title, kind, created_at) VALUES(?, ?, ?, ?, ?)",
		document.ID, document.ProjectID, document.Title, document.Kind, now); err != nil {
		return Document{}, fmt.Errorf("create document: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO document_versions(document_id, version, body, status, created_at) VALUES(?, 1, ?, 'draft', ?)",
		document.ID, document.Body, now); err != nil {
		return Document{}, fmt.Errorf("create document version: %w", err)
	}
	if err = invalidateLayout(ctx, tx, document); err != nil {
		return Document{}, err
	}
	if err := tx.Commit(); err != nil {
		return Document{}, fmt.Errorf("commit document: %w", err)
	}
	return document, nil
}

// ReviseDocument appends a new draft revision without changing existing versions.
func (s *Store) ReviseDocument(ctx context.Context, documentID, body string) (Document, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return Document{}, errors.New("document content is required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Document{}, fmt.Errorf("begin document revision: %w", err)
	}
	defer tx.Rollback()
	var document Document
	err = tx.QueryRowContext(ctx, "SELECT id, project_id, title, kind, created_at FROM documents WHERE id = ?", documentID).
		Scan(&document.ID, &document.ProjectID, &document.Title, &document.Kind, &document.CreatedAt)
	if err != nil {
		return Document{}, fmt.Errorf("find document: %w", err)
	}
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) + 1 FROM document_versions WHERE document_id = ?", documentID).Scan(&document.Version); err != nil {
		return Document{}, fmt.Errorf("read document version: %w", err)
	}
	if document.Kind == "页面原型" {
		if err = validateLayout(body); err != nil {
			return Document{}, err
		}
	}
	document.Body, document.Status = body, "draft"
	if _, err := tx.ExecContext(ctx, "INSERT INTO document_versions(document_id, version, body, status, created_at) VALUES(?, ?, ?, 'draft', ?)",
		document.ID, document.Version, body, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return Document{}, fmt.Errorf("create document revision: %w", err)
	}
	if err = invalidateLayout(ctx, tx, document); err != nil {
		return Document{}, err
	}
	if err := tx.Commit(); err != nil {
		return Document{}, fmt.Errorf("commit document revision: %w", err)
	}
	return document, nil
}

// ListDocuments returns the specification documents for a project.
func (s *Store) ListDocuments(ctx context.Context, projectID string) ([]Document, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT d.id, d.project_id, d.title, d.kind, v.body, v.status, v.version, v.created_at, COALESCE(v.confirmed_at, '') "+
			"FROM documents d JOIN document_versions v ON v.document_id = d.id "+
			"WHERE d.project_id = ? ORDER BY d.created_at DESC, v.version DESC",
		projectID)
	if err != nil {
		return nil, fmt.Errorf("list documents: %w", err)
	}
	defer rows.Close()
	documents := make([]Document, 0)
	for rows.Next() {
		var document Document
		if err := rows.Scan(&document.ID, &document.ProjectID, &document.Title, &document.Kind, &document.Body,
			&document.Status, &document.Version, &document.CreatedAt, &document.ConfirmedAt); err != nil {
			return nil, fmt.Errorf("read document: %w", err)
		}
		documents = append(documents, document)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate documents: %w", err)
	}
	return documents, nil
}

// ConfirmDocument confirms a specification after checking its required sections.
func (s *Store) ConfirmDocument(ctx context.Context, documentID string, version int) (Document, error) {
	document, err := s.getDocument(ctx, documentID)
	if err != nil {
		return Document{}, err
	}
	if version != document.Version {
		return Document{}, errors.New("文档已更新，请刷新后核对最新版本")
	}
	if err := validateSpecification(document.Kind, document.Body); err != nil {
		return Document{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	result, err := s.db.ExecContext(ctx,
		"UPDATE document_versions SET status = 'confirmed', confirmed_at = ? WHERE document_id = ? AND version = ? AND status = 'draft' AND version = (SELECT MAX(version) FROM document_versions WHERE document_id = ?)",
		now, documentID, version, documentID)
	if err != nil {
		return Document{}, fmt.Errorf("confirm specification: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return Document{}, fmt.Errorf("check confirmation: %w", err)
	}
	if changed == 0 {
		if document.Status == "confirmed" {
			return document, nil
		}
		return Document{}, errors.New("文档状态已更新，请刷新后重新核对")
	}
	document.Status = "confirmed"
	document.ConfirmedAt = now
	return document, nil
}

var sectionNumber = regexp.MustCompile(`^(?:[0-9]+[.、)]\s*|[一二三四五六七八九十]+、\s*)`)
var emptyListItem = regexp.MustCompile(`^(?:[-+*]|[0-9]+[.)、])(?:\s*\[[ xX]?\])?$`)

func sectionName(line string) string {
	name := strings.TrimSpace(strings.TrimLeft(line, "#"))
	return strings.TrimRight(sectionNumber.ReplaceAllString(name, ""), "：: ")
}

func validateSpecification(kind, body string) error {
	var required []string
	switch kind {
	case "页面原型":
		return validateLayout(body)
	case "需求规格":
		required = []string{"目标与背景", "范围与约束", "预期行为", "验收标准"}
	case "缺陷规格":
		required = []string{"现象", "复现条件", "预期行为", "回归验证方式"}
	case "技术设计":
		required = []string{"背景与目标", "设计范围", "架构与数据流", "接口与数据结构", "迁移与兼容", "风险与验证"}
	case "PRD", "ADR", "测试计划", "测试报告", "发布说明", "复盘":
		for _, line := range strings.Split(body, "\n") {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "#") {
				return nil
			}
		}
		return errors.New("请填写文档正文")
	default:
		return errors.New("未知文档类型")
	}
	lines := strings.Split(body, "\n")
	pending := false
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			heading := sectionName(line)
			pending = heading == "待决策" || heading == "待确认问题" || heading == "待澄清"
			continue
		}
		if (pending && line != "" && line != "无" && line != "- 无") || strings.Contains(line, "[待决策]") || strings.HasPrefix(strings.TrimLeft(line, "-* "), "待决策：") {
			return errors.New("请先解决影响开工的待决策项，并更新规格或设计正文")
		}
	}
	for _, section := range required {
		found := false
		content := false
		for _, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "#") {
				if found {
					break
				}
				if sectionName(trimmed) == section {
					found = true
				}
				continue
			}
			if found && trimmed != "" {
				if emptyListItem.MatchString(trimmed) {
					return fmt.Errorf("请补充“%s”中的空列表项", section)
				}
				content = true
			}
		}
		if !found {
			return fmt.Errorf("规格缺少“%s”部分", section)
		}
		if !content {
			return fmt.Errorf("“%s”部分还没有填写内容", section)
		}
	}
	return nil
}

func (s *Store) getDocument(ctx context.Context, id string) (Document, error) {
	var document Document
	err := s.db.QueryRowContext(ctx,
		"SELECT d.id, d.project_id, d.title, d.kind, v.body, v.status, v.version, d.created_at, COALESCE(v.confirmed_at, '') "+
			"FROM documents d JOIN document_versions v ON v.document_id = d.id "+
			"WHERE d.id = ? AND v.version = (SELECT MAX(v2.version) FROM document_versions v2 WHERE v2.document_id = d.id)",
		id).Scan(&document.ID, &document.ProjectID, &document.Title, &document.Kind, &document.Body,
		&document.Status, &document.Version, &document.CreatedAt, &document.ConfirmedAt)
	if err != nil {
		return Document{}, err
	}
	return document, nil
}
