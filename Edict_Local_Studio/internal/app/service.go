package app

import (
	"context"
	"errors"
	"github.com/wailsapp/wails/v3/pkg/application"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

type Service struct {
	running   sync.Map
	configDir string
	store     *store.Store
	dataDir   string
}

// NewService opens the local database under the supplied data directory.
func NewService(dataDir string) (*Service, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("data directory is required")
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	configDir := dataDir
	if path, e := os.ReadFile(filepath.Join(configDir, "data-location")); e == nil {
		dataDir = string(path)
		rel, err := filepath.Rel(filepath.Join(configDir, "restores"), dataDir)
		if err != nil || rel == "." || filepath.Base(rel) != rel || rel == ".." {
			return nil, errors.New("恢复目录必须位于安装目录的 data\\restores 内")
		}
		resolved, err := filepath.EvalSymlinks(dataDir)
		if err != nil || !strings.EqualFold(filepath.Clean(dataDir), resolved) {
			return nil, errors.New("恢复目录不可用或已被重定向")
		}
		if _, err := os.Stat(filepath.Join(dataDir, "edict.db")); err != nil {
			return nil, errors.New("数据目录不可用，请重新连接磁盘或检查 " + filepath.Join(configDir, "data-location"))
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	s, err := store.Open(filepath.Join(dataDir, "edict.db"))
	if err != nil {
		return nil, err
	}
	return &Service{store: s, dataDir: dataDir, configDir: configDir}, nil
}

// Close releases the persistent local database.
func (s *Service) Close() error {
	s.running.Range(func(_, v any) bool { v.(context.CancelFunc)(); return true })
	return s.store.Close()
}

// DataDirectory returns the active local data directory.
func (s *Service) DataDirectory() string { return s.dataDir }

func (s *Service) FlowLinks(ctx context.Context, project, scenario string) (string, error) {
	return s.store.FlowLinks(ctx, project, scenario)
}
func (s *Service) SaveFlowLinks(ctx context.Context, project, scenario, data string) error {
	return s.store.SaveFlowLinks(ctx, project, scenario, data)
}

// ListProjects returns active projects.
func (s *Service) ListProjects(ctx context.Context) ([]store.Project, error) {
	return s.store.ListProjects(ctx)
}

// ListArchivedProjects returns archived projects.
func (s *Service) ListArchivedProjects(ctx context.Context) ([]store.Project, error) {
	return s.store.ListArchivedProjects(ctx)
}

// ChooseFolder opens the native picker without granting file access.
func (s *Service) ChooseFolder() (string, error) {
	return application.Get().Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).PromptForSingleSelection()
}

// SaveProject persists project metadata and directory associations together.
func (s *Service) SaveProject(ctx context.Context, project store.Project) (store.Project, error) {
	return s.store.SaveProject(ctx, project)
}

// ArchiveProject archives a project while keeping its history.
func (s *Service) ArchiveProject(ctx context.Context, id string) error {
	return s.store.ArchiveProject(ctx, id)
}

// RestoreProject restores an archived project.
func (s *Service) RestoreProject(ctx context.Context, id string) error {
	return s.store.RestoreProject(ctx, id)
}

// ListDocuments returns specification documents for a project.
func (s *Service) ListDocuments(ctx context.Context, id string) ([]store.Document, error) {
	return s.store.ListDocuments(ctx, id)
}

// CreateDocument creates a draft specification.
func (s *Service) CreateDocument(ctx context.Context, projectID, title, kind, body string) (store.Document, error) {
	return s.store.CreateDocument(ctx, projectID, title, kind, body)
}

// ConfirmDocument confirms a document after checking its required sections.
func (s *Service) ConfirmDocument(ctx context.Context, id string, version int) (store.Document, error) {
	return s.store.ConfirmDocument(ctx, id, version)
}

// ReviseDocument creates a new draft revision and keeps previous versions unchanged.
func (s *Service) ReviseDocument(ctx context.Context, id, body string) (store.Document, error) {
	return s.store.ReviseDocument(ctx, id, body)
}

func (s *Service) RecordActivity(ctx context.Context, id, expected, detail string) error {
	return s.store.Activity(ctx, id, expected, detail)
}

// ListTasks returns tasks for a project.
func (s *Service) ListTasks(ctx context.Context, id string) ([]store.Task, error) {
	return s.store.ListTasks(ctx, id)
}

func (s *Service) TaskReview(ctx context.Context, id string) (store.Review, error) {
	return s.store.TaskReview(ctx, id)
}

func (s *Service) SetTestCommand(ctx context.Context, id, expected string, index int, command string) error {
	return s.store.SetTestCommand(ctx, id, expected, index, command)
}

func (s *Service) RecordVerification(ctx context.Context, id, expected string, index int, artifact, detail string, passed bool) error {
	return s.store.RecordVerification(ctx, id, expected, index, artifact, detail, passed)
}

// CreateTask adds a task that requires a confirmed specification before implementation.
func (s *Service) CreateTask(ctx context.Context, projectID, title, description, documentID string, version int) (store.Task, error) {
	return s.store.CreateTask(ctx, projectID, title, description, documentID, version)
}

// UpdateTaskStatus changes a task using the board's allowed transitions.
func (s *Service) UpdateTaskStatus(ctx context.Context, id, status string) (store.Task, error) {
	return s.store.UpdateTaskStatus(ctx, id, status)
}

func (s *Service) EditTask(ctx context.Context, id, expected, title, description string, details store.TaskDetails) error {
	return s.store.EditTask(ctx, id, expected, title, description, details)
}

// ListTaskDocumentBindings returns specification binding history for a task.
func (s *Service) ListTaskDocumentBindings(ctx context.Context, taskID string) ([]store.DocumentBinding, error) {
	return s.store.ListTaskDocumentBindings(ctx, taskID)
}

// RebindTaskDocument updates the task's active specification version.
func (s *Service) RebindTaskDocument(ctx context.Context, taskID, documentID string, version int) (store.Task, error) {
	return s.store.RebindTaskDocument(ctx, taskID, documentID, version)
}

func (s *Service) ListTickets(ctx context.Context) ([]store.Ticket, error) {
	return s.store.ListTickets(ctx)
}

func (s *Service) SaveTicket(ctx context.Context, ticket store.Ticket, action, note string) error {
	return s.store.SaveTicket(ctx, ticket, action, note)
}

// ListTicketTemplates returns saved templates for manual tickets.
func (s *Service) ListTicketTemplates(ctx context.Context) ([]store.TicketTemplate, error) {
	return s.store.ListTicketTemplates(ctx)
}

// SaveTicketTemplate creates or updates a reusable manual-ticket template.
func (s *Service) SaveTicketTemplate(ctx context.Context, template store.TicketTemplate) error {
	return s.store.SaveTicketTemplate(ctx, &template)
}

// DeleteTicketTemplate removes a saved manual-ticket template.
func (s *Service) DeleteTicketTemplate(ctx context.Context, id string) error {
	return s.store.DeleteTicketTemplate(ctx, id)
}

// CreateWorkLog saves a user-authored work note.
func (s *Service) CreateWorkLog(ctx context.Context, projectID, category, summary, happenedOn string) (store.WorkLog, error) {
	return s.store.CreateWorkLog(ctx, projectID, category, summary, happenedOn)
}

// UpdateWorkLog edits a user-authored work note.
func (s *Service) UpdateWorkLog(ctx context.Context, id, projectID, category, summary, happenedOn string) (store.WorkLog, error) {
	return s.store.UpdateWorkLog(ctx, id, projectID, category, summary, happenedOn)
}

// ListWorkLogs returns records within an inclusive date range.
func (s *Service) ListWorkLogs(ctx context.Context, startDate, endDate, projectID string) ([]store.WorkLog, error) {
	return s.store.ListWorkLogs(ctx, startDate, endDate, projectID)
}

// GenerateWeeklyReport creates an editable draft from work records.
func (s *Service) GenerateWeeklyReport(ctx context.Context, startDate, endDate, projectID string) (store.WeeklyReport, error) {
	return s.store.GenerateWeeklyReport(ctx, startDate, endDate, projectID)
}

// ListWeeklyReports returns saved report drafts.
func (s *Service) ListWeeklyReports(ctx context.Context) ([]store.WeeklyReport, error) {
	return s.store.ListWeeklyReports(ctx)
}

// UpdateWeeklyReport saves edits while preserving source references.
func (s *Service) UpdateWeeklyReport(ctx context.Context, id string, sections store.ReportSections) (store.WeeklyReport, error) {
	return s.store.UpdateWeeklyReport(ctx, id, sections)
}

// ExportWeeklyReportMarkdown renders a safe Markdown report.
func (s *Service) ExportWeeklyReportMarkdown(ctx context.Context, id string) (string, error) {
	return s.store.ExportWeeklyReportMarkdown(ctx, id)
}
