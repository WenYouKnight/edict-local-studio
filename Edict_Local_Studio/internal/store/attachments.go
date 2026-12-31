package store

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"io"
	"os"
	"path/filepath"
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

// DeleteAttachment removes a project record and its owned file. A failed
// file operation rolls the transaction back so the user can retry.
func (s *Store) DeleteAttachment(ctx context.Context, projectID, id string) (string, error) {
	projectID = strings.TrimSpace(projectID)
	id = strings.TrimSpace(id)
	if projectID == "" || id == "" {
		return "", errors.New("附件信息无效")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var path string
	if err := tx.QueryRowContext(ctx, "SELECT storage_path FROM attachments WHERE id=? AND project_id=?", id, projectID).Scan(&path); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM attachments WHERE id=? AND project_id=?", id, projectID); err != nil {
		return "", err
	}
	// 旧版副本可能指向原项目。只删除当前目录中独占的原件。
	var refs int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM attachments WHERE storage_path=? COLLATE NOCASE", path).Scan(&refs); err != nil {
		return "", err
	}
	if path != "" && refs == 0 && filepath.Dir(path) == filepath.Join(s.dir, "attachments", projectID) {
		if err = s.CheckAttachmentPath(projectID, path); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if err == nil {
			trash := path + ".deleting-" + uuid.NewString()
			if err = os.Rename(path, trash); err != nil {
				return "", err
			}
			if err = tx.Commit(); err != nil {
				return "", errors.Join(err, os.Rename(trash, path))
			}
			if err = os.Remove(trash); err != nil {
				return path, errors.Join(errors.New("记录已删除，暂存文件清理失败"), err)
			}
			return path, nil
		}
	}
	return path, tx.Commit()
}

func (s *Store) attachmentDir(project string, create bool) (string, error) {
	if _, err := uuid.Parse(project); err != nil || len(project) != 36 {
		return "", errors.New("项目编号无效")
	}
	dir := s.dir
	for _, name := range []string{"attachments", project} {
		dir = filepath.Join(dir, name)
		if create {
			if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
				return "", err
			}
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return "", err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("附件目录不可用或已重定向")
		}
	}
	return dir, nil
}

// WriteAttachmentFile creates a new private copy without replacing an existing file.
func (s *Store) WriteAttachmentFile(project string, data []byte) (string, error) {
	dir, err := s.attachmentDir(project, true)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, uuid.NewString()+".bin")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", errors.Join(err, os.Remove(path))
	}
	return path, nil
}

// CheckAttachmentPath restricts file access to a regular file in this project's library.
func (s *Store) CheckAttachmentPath(project, path string) error {
	dir, err := s.attachmentDir(project, false)
	if err != nil {
		return err
	}
	if filepath.Dir(path) != dir || filepath.Ext(path) != ".bin" {
		return errors.New("附件不在当前项目资料目录，请重新添加")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("附件不是普通文件")
	}
	return nil
}

func (s *Store) attachmentBytes(project, path string, size int64) ([]byte, error) {
	if err := s.CheckAttachmentPath(project, path); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil {
		return nil, err
	}
	if size > 2<<20 || int64(len(data)) != size {
		return nil, errors.New("附件大小不符")
	}
	return data, nil
}
