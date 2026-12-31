package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Store owns the local project database.
type Store struct {
	db  *sql.DB
	dir string
}

// Open creates or opens the database at path and applies the initial schema.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &Store{db: db, dir: filepath.Dir(path)}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases database resources.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	const schema = `
PRAGMA foreign_keys = ON;
CREATE TABLE IF NOT EXISTS flow_links (
 project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 scenario TEXT NOT NULL, links TEXT NOT NULL, PRIMARY KEY(project_id,scenario)
);
CREATE TABLE IF NOT EXISTS flow_history (
 id INTEGER PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 entry TEXT NOT NULL, scope TEXT NOT NULL, summary TEXT NOT NULL, created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS flow_history_project ON flow_history(project_id,id);
CREATE TABLE IF NOT EXISTS task_events (
 id INTEGER PRIMARY KEY, task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
 kind TEXT NOT NULL, detail TEXT NOT NULL, document_id TEXT, version INTEGER,
 criterion INTEGER, artifact TEXT, created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS task_events_task ON task_events(task_id,id);
CREATE TABLE IF NOT EXISTS task_details (
 task_id TEXT PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 priority TEXT NOT NULL, tags TEXT NOT NULL, due TEXT NOT NULL, impact TEXT NOT NULL,
 design_id TEXT, design_version INTEGER, question TEXT NOT NULL,
 FOREIGN KEY(design_id,design_version) REFERENCES document_versions(document_id,version)
);
CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	goal TEXT NOT NULL DEFAULT '',
	tech_stack TEXT NOT NULL DEFAULT '',
	constraints TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	archived_at TEXT
);
CREATE TABLE IF NOT EXISTS documents (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	title TEXT NOT NULL,
	kind TEXT NOT NULL,
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS documents_project_idx ON documents(project_id, created_at);
CREATE TABLE IF NOT EXISTS document_versions (
	document_id TEXT NOT NULL REFERENCES documents(id) ON DELETE CASCADE,
	version INTEGER NOT NULL,
	body TEXT NOT NULL,
	status TEXT NOT NULL CHECK(status IN ('draft', 'confirmed')),
	created_at TEXT NOT NULL,
	confirmed_at TEXT,
	PRIMARY KEY(document_id, version)
);
CREATE TABLE IF NOT EXISTS tasks (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL CHECK(status IN ('needs_info', 'ready', 'in_progress', 'review', 'done', 'blocked')),
	document_id TEXT,
	document_version INTEGER,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	FOREIGN KEY(document_id, document_version) REFERENCES document_versions(document_id, version)
);
CREATE INDEX IF NOT EXISTS tasks_project_idx ON tasks(project_id, created_at);
CREATE TABLE IF NOT EXISTS task_document_bindings (
	task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
	document_id TEXT NOT NULL,
	document_version INTEGER NOT NULL,
	bound_at TEXT NOT NULL,
	PRIMARY KEY(task_id, document_id, document_version, bound_at),
	FOREIGN KEY(document_id, document_version) REFERENCES document_versions(document_id, version)
);
INSERT OR IGNORE INTO task_document_bindings(task_id, document_id, document_version, bound_at)
SELECT id, document_id, document_version, updated_at FROM tasks t
WHERE document_id IS NOT NULL AND document_version IS NOT NULL
AND NOT EXISTS (SELECT 1 FROM task_document_bindings b WHERE b.task_id=t.id AND b.document_id=t.document_id AND b.document_version=t.document_version);
CREATE TABLE IF NOT EXISTS work_logs (
	id TEXT PRIMARY KEY,
	project_id TEXT REFERENCES projects(id) ON DELETE SET NULL,
	task_id TEXT REFERENCES tasks(id) ON DELETE SET NULL,
	category TEXT NOT NULL,
	summary TEXT NOT NULL,
	happened_on TEXT NOT NULL,
	source TEXT NOT NULL,
	source_key TEXT UNIQUE,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS work_logs_date_idx ON work_logs(happened_on, created_at);
CREATE TABLE IF NOT EXISTS task_owners (
 task_id TEXT PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 department TEXT NOT NULL, owner TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS approval_history (
 id INTEGER PRIMARY KEY, purpose TEXT NOT NULL, scope TEXT NOT NULL, allowed INTEGER NOT NULL, created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS text_plans (
 task_id TEXT NOT NULL REFERENCES tasks(id), version INTEGER NOT NULL, updated TEXT NOT NULL,
 goal TEXT NOT NULL, planner TEXT NOT NULL, body TEXT NOT NULL, state TEXT NOT NULL,
 reviewer TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT '', PRIMARY KEY(task_id,version)
);
CREATE TABLE IF NOT EXISTS text_outputs (
 task_id TEXT NOT NULL, version INTEGER NOT NULL, number INTEGER NOT NULL,
 role TEXT NOT NULL, dependency INTEGER NOT NULL, body TEXT NOT NULL,
 PRIMARY KEY(task_id,version,number), FOREIGN KEY(task_id,version) REFERENCES text_plans(task_id,version)
);
CREATE TABLE IF NOT EXISTS text_jobs (
 task_id TEXT NOT NULL, version INTEGER NOT NULL, number INTEGER NOT NULL,
 goal TEXT NOT NULL, dependencies TEXT NOT NULL,
 PRIMARY KEY(task_id,version,number),
 FOREIGN KEY(task_id,version) REFERENCES text_plans(task_id,version)
);
CREATE TABLE IF NOT EXISTS text_attempts (
 task_id TEXT NOT NULL, version INTEGER NOT NULL, job INTEGER NOT NULL, attempt INTEGER NOT NULL,
 role TEXT NOT NULL, model TEXT NOT NULL, state TEXT NOT NULL, started INTEGER NOT NULL,
 output INTEGER, PRIMARY KEY(task_id,version,job,attempt),
 FOREIGN KEY(task_id,version,job) REFERENCES text_jobs(task_id,version,number),
 FOREIGN KEY(task_id,version,output) REFERENCES text_outputs(task_id,version,number)
);
CREATE UNIQUE INDEX IF NOT EXISTS active_job ON text_attempts(task_id,version,job) WHERE state IN ('执行中','已完成');
CREATE TABLE IF NOT EXISTS agent_roles (
 name TEXT PRIMARY KEY, department TEXT NOT NULL, inputs TEXT NOT NULL, outputs TEXT NOT NULL, done TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS tickets (
 id TEXT PRIMARY KEY, log_id TEXT REFERENCES work_logs(id), project_id TEXT REFERENCES projects(id) ON DELETE SET NULL,
 title TEXT NOT NULL, criteria TEXT NOT NULL, department TEXT NOT NULL, owner TEXT NOT NULL,
 status TEXT NOT NULL, revision INTEGER NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS team_members (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, role TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(name,role)
);
CREATE TABLE IF NOT EXISTS project_members (
 project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 member_id TEXT NOT NULL REFERENCES team_members(id) ON DELETE CASCADE,
 added_at TEXT NOT NULL, PRIMARY KEY(project_id,member_id)
);
CREATE TABLE IF NOT EXISTS project_schedule (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 document_id TEXT NOT NULL, document_version INTEGER NOT NULL,
 requester TEXT NOT NULL DEFAULT '我', member_id TEXT NOT NULL REFERENCES team_members(id), due_date TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('planned','in_progress','blocked','completed')) ,
 progress TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
 FOREIGN KEY(document_id,document_version) REFERENCES document_versions(document_id,version),
 UNIQUE(project_id,document_id,document_version)
);
CREATE INDEX IF NOT EXISTS project_schedule_due_idx ON project_schedule(due_date,status);
CREATE TABLE IF NOT EXISTS schedule_events (
 id INTEGER PRIMARY KEY, schedule_id TEXT NOT NULL REFERENCES project_schedule(id) ON DELETE CASCADE,
 status TEXT NOT NULL, progress TEXT NOT NULL, created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS schedule_events_item_idx ON schedule_events(schedule_id,id);
CREATE TABLE IF NOT EXISTS schedule_reminders (
 schedule_id TEXT NOT NULL REFERENCES project_schedule(id) ON DELETE CASCADE,
 reminder_key TEXT NOT NULL, sent_at TEXT NOT NULL,
 PRIMARY KEY(schedule_id,reminder_key)
);
CREATE TABLE IF NOT EXISTS ticket_templates (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, title TEXT NOT NULL DEFAULT '',
 department TEXT NOT NULL DEFAULT '', criteria TEXT NOT NULL,
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS ticket_events (
 ticket_id TEXT NOT NULL REFERENCES tickets(id), revision INTEGER NOT NULL,
 summary TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY(ticket_id,revision)
);
CREATE TABLE IF NOT EXISTS weekly_reports (
	id TEXT PRIMARY KEY,
	project_id TEXT REFERENCES projects(id) ON DELETE SET NULL,
	start_date TEXT NOT NULL,
	end_date TEXT NOT NULL,
	completed TEXT NOT NULL DEFAULT '',
	ongoing TEXT NOT NULL DEFAULT '',
	risks TEXT NOT NULL DEFAULT '',
	miscellaneous TEXT NOT NULL DEFAULT '',
	next_week TEXT NOT NULL DEFAULT '',
	sources_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS weekly_reports_date_idx ON weekly_reports(start_date DESC, created_at DESC);
CREATE TABLE IF NOT EXISTS attachments (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 name TEXT NOT NULL, mime_type TEXT NOT NULL, size INTEGER NOT NULL, storage_path TEXT NOT NULL,
 extracted_text TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS attachments_project_idx ON attachments(project_id, created_at DESC);
`
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	for _, column := range []struct{ name, definition string }{
		{"goal", "TEXT NOT NULL DEFAULT ''"},
		{"tech_stack", "TEXT NOT NULL DEFAULT ''"},
		{"constraints", "TEXT NOT NULL DEFAULT ''"},
	} {
		rows, err := s.db.QueryContext(ctx, "PRAGMA table_info(projects)")
		if err != nil {
			return fmt.Errorf("inspect project schema: %w", err)
		}
		found := false
		for rows.Next() {
			var cid, notnull, pk int
			var name, columnType string
			var defaultValue any
			if err := rows.Scan(&cid, &name, &columnType, &notnull, &defaultValue, &pk); err != nil {
				rows.Close()
				return fmt.Errorf("read project schema: %w", err)
			}
			if name == column.name {
				found = true
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if !found {
			if _, err := s.db.ExecContext(ctx, "ALTER TABLE projects ADD COLUMN "+column.name+" "+column.definition); err != nil {
				return fmt.Errorf("add project field %s: %w", column.name, err)
			}
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
 CREATE TABLE IF NOT EXISTS project_folders (
 id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 name TEXT NOT NULL, role TEXT NOT NULL DEFAULT '', path TEXT NOT NULL,
 revision INTEGER NOT NULL DEFAULT 1, active INTEGER NOT NULL DEFAULT 1
 );
 CREATE INDEX IF NOT EXISTS project_folders_project_idx ON project_folders(project_id,active);
 CREATE TABLE IF NOT EXISTS schema_migrations(name TEXT PRIMARY KEY);
 INSERT INTO project_folders(id,project_id,name,path)
 SELECT 'legacy-'||id,id,name,path FROM projects WHERE trim(path)<>'' AND NOT EXISTS
 (SELECT 1 FROM schema_migrations WHERE name='project_folders');
 INSERT OR IGNORE INTO schema_migrations(name) VALUES('project_folders');`)
	if err != nil {
		return fmt.Errorf("迁移项目目录失败: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, "PRAGMA table_info(project_schedule)")
	if err != nil {
		return err
	}
	foundRequester := false
	for rows.Next() {
		var cid, notnull, pk int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notnull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == "requester" {
			foundRequester = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if !foundRequester {
		if _, err := s.db.ExecContext(ctx, "ALTER TABLE project_schedule ADD COLUMN requester TEXT NOT NULL DEFAULT '我'"); err != nil {
			return fmt.Errorf("add schedule requester: %w", err)
		}
	}
	return s.migrateSchedule(ctx)
}

func safeTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", errors.New("title is required")
	}
	if len([]rune(title)) > 200 {
		return "", errors.New("title must be at most 200 characters")
	}
	return title, nil
}
