package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Project is a local workspace managed by the application.
type Project struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Goal        string   `json:"goal"`
	TechStack   string   `json:"techStack"`
	Constraints string   `json:"constraints"`
	Folders     []Folder `json:"folders"`
	CreatedAt   string   `json:"createdAt"`
}

// Folder identifies a project-specific association, never a filesystem permission.
type Folder struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Path     string `json:"path"`
	Revision int    `json:"revision"`
}

func (s *Store) SaveProject(ctx context.Context, p Project) (Project, error) {
	name, err := safeTitle(p.Name)
	if err != nil {
		return Project{}, err
	}
	p.Name = name
	p.Description = strings.TrimSpace(p.Description)
	p.Goal = strings.TrimSpace(p.Goal)
	p.TechStack = strings.TrimSpace(p.TechStack)
	p.Constraints = strings.TrimSpace(p.Constraints)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Project{}, err
	}
	defer tx.Rollback()
	if p.ID == "" {
		p.ID = uuid.NewString()
		p.CreatedAt = time.Now().UTC().Format(time.RFC3339)
		_, err = tx.ExecContext(ctx, "INSERT INTO projects(id,name,description,goal,tech_stack,constraints,created_at) VALUES(?,?,?,?,?,?,?)", p.ID, p.Name, p.Description, p.Goal, p.TechStack, p.Constraints, p.CreatedAt)
	} else {
		err = tx.QueryRowContext(ctx, "UPDATE projects SET name=?,description=?,goal=?,tech_stack=?,constraints=? WHERE id=? AND archived_at IS NULL RETURNING created_at", p.Name, p.Description, p.Goal, p.TechStack, p.Constraints, p.ID).Scan(&p.CreatedAt)
	}
	if err != nil {
		return Project{}, fmt.Errorf("保存项目失败: %w", err)
	}
	if err := saveFolders(ctx, tx, p.ID, p.Folders); err != nil {
		return Project{}, err
	}
	if err := tx.Commit(); err != nil {
		return Project{}, err
	}
	return p, nil
}

func saveFolders(ctx context.Context, tx *sql.Tx, projectID string, folders []Folder) error {
	rows, err := tx.QueryContext(ctx, "SELECT id,path,revision FROM project_folders WHERE project_id=? AND active=1", projectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	existing := map[string]Folder{}
	for rows.Next() {
		var f Folder
		if err := rows.Scan(&f.ID, &f.Path, &f.Revision); err != nil {
			return err
		}
		existing[f.ID] = f
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range folders {
		f := &folders[i]
		f.Path = filepath.Clean(strings.TrimSpace(f.Path))
		if !filepath.IsAbs(f.Path) {
			return errors.New("请为每个文件夹填写绝对路径")
		}
		for _, other := range folders[:i] {
			if strings.EqualFold(f.Path, other.Path) {
				return errors.New("同一项目不能重复关联同一文件夹")
			}
		}
		f.Name = strings.TrimSpace(f.Name)
		if f.Name == "" {
			f.Name = filepath.Base(f.Path)
		}
		f.Role = strings.TrimSpace(f.Role)
		if f.ID == "" {
			f.ID = uuid.NewString()
			f.Revision = 1
			_, err = tx.ExecContext(ctx, "INSERT INTO project_folders(id,project_id,name,role,path) VALUES(?,?,?,?,?)", f.ID, projectID, f.Name, f.Role, f.Path)
		} else {
			old, ok := existing[f.ID]
			if !ok || old.Revision != f.Revision {
				return errors.New("目录关联已变更，请刷新项目后重试")
			}
			delete(existing, f.ID)
			if old.Path != f.Path {
				f.Revision++
			}
			_, err = tx.ExecContext(ctx, "UPDATE project_folders SET name=?,role=?,path=?,revision=? WHERE id=? AND project_id=?", f.Name, f.Role, f.Path, f.Revision, f.ID, projectID)
		}
		if err != nil {
			return err
		}
	}
	for id := range existing {
		if _, err := tx.ExecContext(ctx, "UPDATE project_folders SET active=0 WHERE id=? AND project_id=?", id, projectID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	return s.listProjects(ctx, false)
}
func (s *Store) ListArchivedProjects(ctx context.Context) ([]Project, error) {
	return s.listProjects(ctx, true)
}

func (s *Store) listProjects(ctx context.Context, archived bool) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id,p.name,p.description,p.goal,p.tech_stack,p.constraints,p.created_at,
 COALESCE(f.id,''),COALESCE(f.name,''),COALESCE(f.role,''),COALESCE(f.path,''),COALESCE(f.revision,0)
 FROM projects p LEFT JOIN project_folders f ON p.id=f.project_id AND f.active=1
 WHERE (p.archived_at IS NOT NULL)=? ORDER BY p.archived_at DESC,p.created_at DESC,p.id,f.rowid`, archived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := []Project{}
	for rows.Next() {
		var p Project
		var f Folder
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.Goal, &p.TechStack, &p.Constraints, &p.CreatedAt, &f.ID, &f.Name, &f.Role, &f.Path, &f.Revision); err != nil {
			return nil, err
		}
		if len(projects) == 0 || projects[len(projects)-1].ID != p.ID {
			p.Folders = []Folder{}
			projects = append(projects, p)
		}
		if f.ID != "" {
			last := &projects[len(projects)-1]
			last.Folders = append(last.Folders, f)
		}
	}
	return projects, rows.Err()
}

// ArchiveProject moves a project out of the active list without deleting its data.
func (s *Store) ArchiveProject(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("project id is required")
	}
	result, err := s.db.ExecContext(ctx, "UPDATE projects SET archived_at = ? WHERE id = ? AND archived_at IS NULL",
		time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("archive project: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check archived project: %w", err)
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// RestoreProject returns an archived project to the active list.
func (s *Store) RestoreProject(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("project id is required")
	}
	result, err := s.db.ExecContext(ctx, "UPDATE projects SET archived_at = NULL WHERE id = ? AND archived_at IS NOT NULL", id)
	if err != nil {
		return fmt.Errorf("restore project: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed == 0 {
		return sql.ErrNoRows
	}
	return nil
}
