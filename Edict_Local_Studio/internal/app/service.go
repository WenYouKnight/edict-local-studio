package app

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"github.com/wailsapp/wails/v3/pkg/application"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

type Service struct {
	running        sync.Map
	configDir      string
	store          *store.Store
	dataDir        string
	reminderCancel context.CancelFunc
	reminderWG     sync.WaitGroup
	reminderMu     sync.Mutex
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
	service := &Service{store: s, dataDir: dataDir, configDir: configDir}
	service.startScheduleReminderLoop()
	return service, nil
}

// Close releases the persistent local database.
func (s *Service) Close() error {
	if s.reminderCancel != nil {
		s.reminderCancel()
		s.reminderWG.Wait()
	}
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

// ListTeamMembers returns reusable local project members.
func (s *Service) ListTeamMembers(ctx context.Context) ([]store.TeamMember, error) {
	return s.store.ListTeamMembers(ctx)
}

// SaveTeamMember creates or updates a reusable project member.
func (s *Service) SaveTeamMember(ctx context.Context, member store.TeamMember) (store.TeamMember, error) {
	return s.store.SaveTeamMember(ctx, member)
}

// AddProjectMember adds a reusable member to a project.
func (s *Service) AddProjectMember(ctx context.Context, projectID, memberID string) error {
	return s.store.AddProjectMember(ctx, projectID, memberID)
}

// RemoveProjectMember removes an unused member from a project.
func (s *Service) RemoveProjectMember(ctx context.Context, projectID, memberID string) error {
	return s.store.RemoveProjectMember(ctx, projectID, memberID)
}

// ListProjectMembers returns members assigned to a project.
func (s *Service) ListProjectMembers(ctx context.Context, projectID string) ([]store.TeamMember, error) {
	return s.store.ListProjectMembers(ctx, projectID)
}

// ListSchedule returns one project's schedule or all projects when projectID is empty.
func (s *Service) ListSchedule(ctx context.Context, projectID string) ([]store.ScheduleItem, error) {
	return s.store.ListSchedule(ctx, projectID)
}

// SaveSchedule adds an assigned confirmed requirement to the project schedule.
func (s *Service) SaveSchedule(ctx context.Context, item store.ScheduleItem) (store.ScheduleItem, error) {
	return s.store.SaveSchedule(ctx, item)
}

// UpdateSchedule records a project member's progress update.
func (s *Service) UpdateSchedule(ctx context.Context, id, expectedUpdatedAt, status, progress string) (store.ScheduleItem, error) {
	return s.store.UpdateSchedule(ctx, id, expectedUpdatedAt, status, progress)
}

// EditSchedule updates a schedule deadline and assignee.
func (s *Service) EditSchedule(ctx context.Context, id, expectedUpdatedAt, requester, memberID, dueDate string) error {
	return s.store.EditSchedule(ctx, id, expectedUpdatedAt, requester, memberID, dueDate)
}

// ListDocuments returns specification documents for a project.
func (s *Service) ListDocuments(ctx context.Context, id string) ([]store.Document, error) {
	return s.store.ListDocuments(ctx, id)
}

// CreateDocument creates a draft specification.
func (s *Service) CreateDocument(ctx context.Context, projectID, title, kind, body string) (store.Document, error) {
	return s.store.CreateDocument(ctx, projectID, title, kind, body)
}

// SaveAttachment stores an approved local attachment and its optional extracted text.
func (s *Service) SaveAttachment(ctx context.Context, projectID, name, mimeType, dataBase64, extractedText string) (store.Attachment, error) {
	if len(dataBase64) > 3*1024*1024 {
		return store.Attachment{}, errors.New("附件超过 2 MiB")
	}
	data, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return store.Attachment{}, errors.New("附件内容无效")
	}
	if len(data) > 2*1024*1024 {
		return store.Attachment{}, errors.New("附件超过 2 MiB")
	}
	if strings.TrimSpace(extractedText) == "" {
		extractedText = extractAttachmentText(name, data)
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return store.Attachment{}, errors.New("项目不能为空")
	}
	path, err := s.store.WriteAttachmentFile(projectID, data)
	if err != nil {
		return store.Attachment{}, err
	}
	a, err := s.store.SaveAttachment(ctx, projectID, name, mimeType, path, extractedText, int64(len(data)))
	if err != nil {
		_ = os.Remove(path)
		return store.Attachment{}, err
	}
	return a, nil
}

func extractAttachmentText(name string, data []byte) string {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".docx":
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return ""
		}
		var out strings.Builder
		for _, f := range z.File {
			if f.Name != "word/document.xml" {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return ""
			}
			b, err := io.ReadAll(io.LimitReader(r, 2<<20))
			_ = r.Close()
			if err != nil {
				return ""
			}
			t := regexp.MustCompile(`<[^>]+>`).ReplaceAllString(string(b), " ")
			out.WriteString(html.UnescapeString(t))
		}
		return strings.TrimSpace(out.String())
	case ".pdf":
		matches := regexp.MustCompile(`\(([^()]*)\)`).FindAllSubmatch(data, -1)
		parts := make([]string, 0, len(matches))
		for _, m := range matches {
			if len(m) > 1 {
				parts = append(parts, string(m[1]))
			}
		}
		return strings.TrimSpace(strings.Join(parts, " "))
	default:
		return ""
	}
}

// ListAttachments returns local attachments registered for a project.
func (s *Service) ListAttachments(ctx context.Context, projectID string) ([]store.Attachment, error) {
	return s.store.ListAttachments(ctx, projectID)
}

// DeleteAttachment removes a project attachment and its local file.
func (s *Service) DeleteAttachment(ctx context.Context, projectID, id string) error {
	_, err := s.store.DeleteAttachment(ctx, projectID, id)
	return err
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

// ChangeSchedule applies assignment, progress and acceptance in one transaction.
func (s *Service) ChangeSchedule(ctx context.Context, c store.ScheduleChange) error {
	return s.store.ChangeSchedule(ctx, c)
}

// ScheduleHistory lists a schedule's events in reverse chronological order.
func (s *Service) ScheduleHistory(ctx context.Context, id string) ([]store.ScheduleEvent, error) {
	return s.store.ScheduleHistory(ctx, id)
}

// ScheduleDeliveries lists recent Feishu attempts.
func (s *Service) ScheduleDeliveries(ctx context.Context) ([]store.ScheduleDelivery, error) {
	return s.store.ScheduleDeliveries(ctx)
}
