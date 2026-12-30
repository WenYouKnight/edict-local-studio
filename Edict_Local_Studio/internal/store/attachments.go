package store

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"strings"
	"time"
)

type Attachment struct {
	ID            string `json:"id"`
	ProjectID     string `json:"projectId"`
	Name          string `json:"name"`
	MimeType      string `json:"mimeType"`
	Size          int64  `json:"size"`
	StoragePath   string `json:"storagePath"`
	ExtractedText string `json:"extractedText,omitempty"`
	CreatedAt     string `json:"createdAt"`
}

func (s *Store) SaveAttachment(ctx context.Context, projectID, name, mimeType, storagePath, extractedText string, size int64) (Attachment, error) {
	projectID = strings.TrimSpace(projectID)
	name = strings.TrimSpace(name)
	mimeType = strings.TrimSpace(mimeType)
	storagePath = strings.TrimSpace(storagePath)
	if projectID == "" || name == "" || storagePath == "" || size < 0 {
		return Attachment{}, errors.New("附件信息无效")
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM projects WHERE id=?", projectID).Scan(&exists); err != nil {
		return Attachment{}, err
	}
	if exists != 1 {
		return Attachment{}, errors.New("项目不存在")
	}
	a := Attachment{ID: uuid.NewString(), ProjectID: projectID, Name: name, MimeType: mimeType, Size: size, StoragePath: storagePath, ExtractedText: extractedText, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	_, err := s.db.ExecContext(ctx, "INSERT INTO attachments(id,project_id,name,mime_type,size,storage_path,extracted_text,created_at) VALUES(?,?,?,?,?,?,?,?)", a.ID, a.ProjectID, a.Name, a.MimeType, a.Size, a.StoragePath, a.ExtractedText, a.CreatedAt)
	return a, err
}

func (s *Store) ListAttachments(ctx context.Context, projectID string) ([]Attachment, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,project_id,name,mime_type,size,storage_path,extracted_text,created_at FROM attachments WHERE project_id=? ORDER BY created_at DESC", projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Attachment{}
	for rows.Next() {
		var a Attachment
		if err := rows.Scan(&a.ID, &a.ProjectID, &a.Name, &a.MimeType, &a.Size, &a.StoragePath, &a.ExtractedText, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteAttachment removes one attachment belonging to the specified project and returns its file path.
func (s *Store) DeleteAttachment(ctx context.Context, projectID, id string) (string, error) {
	projectID = strings.TrimSpace(projectID)
	id = strings.TrimSpace(id)
	if projectID == "" || id == "" {
		return "", errors.New("附件信息无效")
	}
	var path string
	if err := s.db.QueryRowContext(ctx, "SELECT storage_path FROM attachments WHERE id=? AND project_id=?", id, projectID).Scan(&path); err != nil {
		return "", err
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM attachments WHERE id=? AND project_id=?", id, projectID); err != nil {
		return "", err
	}
	return path, nil
}
