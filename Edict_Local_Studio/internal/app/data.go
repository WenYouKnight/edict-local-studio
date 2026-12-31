package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *Service) Approvals(ctx context.Context) ([]string, error) { return s.store.Approvals(ctx) }

func (s *Service) consent(ctx context.Context, purpose, scope, details string) bool {
	allowed := approve(purpose, scope+"\n"+details)
	return s.store.RecordApproval(ctx, purpose, scope, allowed) == nil && allowed
}

func approve(title, message string) bool {
	ok := false
	d := application.Get().Dialog.Question().SetTitle(title).SetMessage(message)
	d.AddButton("允许一次").OnClick(func() { ok = true })
	d.AddButton("拒绝").SetAsDefault().SetAsCancel()
	d.Show()
	return ok
}

func (s *Service) Health(ctx context.Context) (string, error) {
	if err := s.store.Health(ctx); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s · %s/%s · SQLite 完整性与外键检查通过 · %s", time.Now().Format(time.RFC3339), runtime.GOOS, runtime.GOARCH, runtime.Version()), nil
}

const maxBackup = 256 << 20

func (s *Service) ExportData(ctx context.Context, project string, diagnostic bool) (string, error) {
	var err error
	kind := "全部业务数据"
	if project != "" {
		kind = "单项目数据"
	}
	warning := "含附件原件、路径和用户输入正文，请检查敏感信息并妥善保存。排除模型凭据、源码和 WebView 本地偏好。"
	if diagnostic {
		kind = "诊断"
		warning = "只含时间、平台、运行时版本和数据库检查结论。"
	}
	path := filepath.Join(s.configDir, "backups", "Edict-"+kind+"-"+time.Now().Format("20060102-150405")+".json")
	if !approve("导出"+kind, path+"\n"+warning) {
		return "", errors.New("已取消导出")
	}
	var data []byte
	if diagnostic {
		result, e := s.Health(ctx)
		if e != nil {
			result = "数据库检查失败，请保留原库并检查磁盘"
		}
		data = []byte(fmt.Sprintf("{\"health\":%q}", result))
	} else {
		data, err = s.store.Backup(ctx, project)
		if err != nil {
			return "", err
		}
		if len(data) > maxBackup {
			return "", errors.New("备份超过 256 MiB，请按项目分别导出")
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return path, nil
}

func readBackup() ([]byte, error) {
	path, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).PromptForSingleSelection()
	if err != nil {
		return nil, err
	}
	if path == "" || !approve("读取本地备份", "仅导入可信来源的 Edict JSON 文件。旧版备份不含附件原件，需要重新添加。校验值不能证明来源。\n"+path) {
		return nil, errors.New("已取消读取")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBackup+1))
	if len(data) > maxBackup {
		return nil, errors.New("文件过大")
	}
	return data, err
}

// SaveMarkdown saves a generated document in the application's exports directory.
func (s *Service) SaveMarkdown(name, content string) (string, error) {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, name)
	name = strings.Trim(name, " .")
	title := []rune(strings.TrimSuffix(name, ".md"))
	if len(title) > 70 {
		title = title[:70]
	}
	f, err := os.CreateTemp(filepath.Join(s.configDir, "exports"), "Edict-"+string(title)+"-*.md")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(content)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func (s *Service) ImportProject(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("请为副本填写新名称")
	}
	data, err := readBackup()
	if err != nil {
		return err
	}
	return s.store.Restore(ctx, data, name)
}

// PrepareData creates a separate, verified copy and keeps the active database untouched.
func (s *Service) PrepareData(ctx context.Context, restore bool) (string, error) {
	var raw []byte
	var err error
	if restore {
		raw, err = readBackup()
	} else {
		raw, err = s.store.Backup(ctx, "")
	}
	if err != nil {
		return "", err
	}
	path := filepath.Join(s.configDir, "restores", "Edict-"+time.Now().Format("20060102-150405"))
	if !approve("下次启动切换数据目录", "写入新副本并保留原库：\n"+path+"\n完成后请立即重启。重启前的后续变更只写入旧库。") {
		return "", errors.New("已取消切换")
	}
	if err = os.Mkdir(path, 0700); err != nil {
		return "", err
	}
	target, err := store.Open(filepath.Join(path, "edict.db"))
	if err != nil {
		return "", err
	}
	err = target.Restore(ctx, raw, "")
	if err == nil {
		err = target.Health(ctx)
	}
	closeErr := target.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	f, err := os.CreateTemp(s.configDir, "location-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(path)
	closeErr = f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err = os.Rename(f.Name(), filepath.Join(s.configDir, "data-location")); err != nil {
		return "", err
	}
	return "已校验，请立即重启切换到 " + path, nil
}
