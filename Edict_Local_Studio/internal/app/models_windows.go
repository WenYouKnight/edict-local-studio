package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"golang.org/x/sys/windows"
)

type Model struct {
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint"`
	Name     string `json:"name"`
}
type profile struct {
	Model
	Key string
}

var endpoints = map[string]string{"OpenAI": "https://api.openai.com/v1/chat/completions", "DeepSeek": "https://api.deepseek.com/chat/completions", "兼容服务": ""}

func protect(data []byte, decrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("凭据为空")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if decrypt {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	return bytes.Clone(buf), nil
}

func (s *Service) profilePath(provider string) (string, error) {
	if _, ok := endpoints[provider]; !ok {
		return "", errors.New("未知服务商")
	}
	return filepath.Join(s.configDir, provider+".dpapi"), nil
}
func (s *Service) profile(provider string) (profile, error) {
	var p profile
	path, err := s.profilePath(provider)
	if err != nil {
		return p, err
	}
	encrypted, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	plain, err := protect(encrypted, true)
	if err != nil {
		return p, err
	}
	defer clear(plain)
	if json.Unmarshal(plain, &p) != nil || p.Provider != provider {
		return profile{}, errors.New("请重新配置模型")
	}
	return p, nil
}
func (s *Service) Models() ([]Model, error) {
	models := []Model{}
	for _, name := range []string{"OpenAI", "DeepSeek", "兼容服务"} {
		p, err := s.profile(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		models = append(models, p.Model)
	}
	return models, nil
}

func (s *Service) ConnectModel(ctx context.Context, m Model, key string) error {
	path, err := s.profilePath(m.Provider)
	if err != nil {
		return err
	}
	u, err := url.Parse(m.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || strings.TrimSpace(m.Name) == "" || strings.TrimSpace(key) == "" {
		return errors.New("请填写 HTTPS 完整接口地址、模型和密钥，地址不能含凭据或查询参数")
	}
	if fixed := endpoints[m.Provider]; fixed != "" && fixed != m.Endpoint {
		return errors.New("自定义地址请选择兼容服务")
	}
	if !s.consent(ctx, "模型连接测试", m.Provider+" · "+m.Name+" · "+u.Host, m.Endpoint+"\n将发送本次填写的密钥和固定文本 OK，可能产生费用。验证成功后以 Windows DPAPI 加密保存并替换同名配置。") {
		return errors.New("已取消连接")
	}
	p := profile{m, key}
	if _, err = chat(ctx, p, "Reply OK"); err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	defer clear(raw)
	blob, err := protect(raw, false)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.configDir, "model-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(blob)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
func (s *Service) DisconnectModel(provider string) error {
	path, err := s.profilePath(provider)
	if err != nil {
		return err
	}
	if !approve("移除模型配置", "删除本机 "+provider+" 的加密配置并停止其请求，已发送的数据无法撤回。") {
		return errors.New("已取消")
	}
	if err = os.Remove(path); err != nil {
		return err
	}
	s.StopModel(provider)
	return nil
}
func chat(ctx context.Context, p profile, prompt string) (string, error) {
	body, err := json.Marshal(map[string]any{"model": p.Name, "messages": []map[string]string{{"role": "user", "content": prompt}}})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", p.Endpoint, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("地址无效")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.Key)
	client := http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("请求中止或网络异常，请检查网络与证书")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("模型返回 HTTP %d，请核对接口、模型、密钥和额度", res.StatusCode)
	}
	var reply struct {
		Choices []struct{ Message struct{ Content string } }
	}
	if json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&reply) != nil || len(reply.Choices) == 0 || strings.TrimSpace(reply.Choices[0].Message.Content) == "" {
		return "", errors.New("响应为空、过大或不兼容 Chat Completions")
	}
	return strings.ReplaceAll(reply.Choices[0].Message.Content, p.Key, "[已隐藏]"), nil
}
func (s *Service) Roles(ctx context.Context) ([]store.Role, error)  { return s.store.Roles(ctx) }
func (s *Service) SaveRole(ctx context.Context, r store.Role) error { return s.store.SaveRole(ctx, r) }
func (s *Service) StopModel(provider string) {
	s.stopJobs(func(k jobKey) bool { return k.Provider == provider })
	if cancel, ok := s.running.Load(provider); ok {
		cancel.(context.CancelFunc)()
	}
}
func (s *Service) Plans(ctx context.Context, id string) ([]store.TextPlan, error) {
	return s.store.Plans(ctx, id)
}
func (s *Service) ControlPlan(ctx context.Context, id, expected string, version int, action string) error {
	if action != "暂停" && action != "恢复" && action != "取消" {
		return errors.New("无效操作")
	}
	err := s.store.PlanAction(ctx, id, expected, store.PlanStep{Version: version, Stage: action, Role: "用户"}, "")
	if err == nil && action == "取消" {
		s.stopJobs(func(k jobKey) bool { return k.Ref.TaskID == id && k.Ref.Version == version })
	}
	return err
}

func (s *Service) AskModel(ctx context.Context, m Model, taskID, expected string, step store.PlanStep, prompt string) (string, error) {
	if strings.TrimSpace(prompt) == "" || len(prompt) > 256<<10 {
		return "", errors.New("请提供 256 KiB 以内的文本")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if _, busy := s.running.LoadOrStore(m.Provider, cancel); busy {
		return "", errors.New("该服务商已有请求在运行")
	}
	defer s.running.Delete(m.Provider)
	p, err := s.profile(m.Provider)
	if err != nil || p.Model != m {
		return "", errors.New("配置已变更，请刷新模型")
	}
	label := step.Role + " · " + step.Stage + " · " + m.Provider + " / " + m.Name
	planned := step.Stage != "文本建议" || taskID != ""
	if planned {
		if step.Stage != "制定计划" && step.Stage != "独立审议" && step.Stage != "按计划建议" && step.Stage != "文本建议" {
			return "", errors.New("无效阶段")
		}
		if err = s.store.PlanAction(ctx, taskID, expected, step, ""); err != nil {
			return "", err
		}
	}
	u, err := url.Parse(m.Endpoint)
	if err != nil {
		return "", errors.New("请重新配置服务地址")
	}
	if !s.consent(ctx, "本次外发授权", label+" · "+u.Host, m.Endpoint+fmt.Sprintf("\n发送已预览的全部文本（%d 字节）用于生成建议。无目录、命令或写入权限。可能产生费用。", len(prompt))) {
		return "", errors.New("已拒绝发送")
	}
	if planned {
		if err = s.store.PlanAction(ctx, taskID, expected, step, ""); err != nil {
			return "", err
		}
	}
	if err = s.store.Activity(ctx, taskID, expected, label+" · 已授权发送"); err != nil {
		return "", err
	}
	answer, err := chat(ctx, p, prompt)
	if err == nil && planned {
		if e := s.store.PlanAction(ctx, taskID, expected, step, answer); e != nil {
			return "", e
		}
	}
	detail := label + " · 请求失败或停止"
	if err == nil {
		detail = label + " · 已返回建议，未经用户验收\n" + answer
	}
	if e := s.store.Activity(context.WithoutCancel(ctx), taskID, expected, detail); e != nil {
		return "", e
	}
	return answer, err
}

func findCodex() string {
	path, _ := exec.LookPath("codex.exe")
	for _, p := range []string{path, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Codex", "codex.exe"), filepath.Join(os.Getenv("USERPROFILE"), ".local", "bin", "codex.exe")} {
		if info, err := os.Stat(p); err == nil && filepath.IsAbs(p) && !info.IsDir() {
			return p
		}
	}
	return packagedCodex()
}

func packagedCodex() string {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	list := kernel.NewProc("GetPackagesByPackageFamily")
	pathOf := kernel.NewProc("GetPackagePathByFullName")
	if list.Find() != nil || pathOf.Find() != nil {
		return ""
	}
	family := windows.StringToUTF16Ptr("OpenAI.Codex_2p2nqsd0c76g0")
	var count, size uint32
	rc, _, _ := list.Call(uintptr(unsafe.Pointer(family)), uintptr(unsafe.Pointer(&count)), 0, uintptr(unsafe.Pointer(&size)), 0)
	if rc != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) || count == 0 || size == 0 {
		return ""
	}
	names := make([]*uint16, count)
	buf := make([]uint16, size)
	rc, _, _ = list.Call(uintptr(unsafe.Pointer(family)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&names[0])), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&buf[0])))
	if rc != 0 {
		return ""
	}
	for _, name := range names[:count] {
		var root [32768]uint16
		n := uint32(len(root))
		rc, _, _ = pathOf.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&root[0])))
		if rc != 0 {
			continue
		}
		path := filepath.Join(windows.UTF16ToString(root[:]), "app", "resources", "codex.exe")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
	}
	return ""
}
func (s *Service) CodexPath() string { return findCodex() }
func (s *Service) CheckCodex(ctx context.Context) (string, error) {
	path := findCodex()
	if path == "" {
		return "", errors.New("未能定位当前 Windows 用户的 Codex CLI。请检查桌面版安装或 PATH，然后重新检测")
	}
	if !s.consent(ctx, "Codex 本机检测", path, "仅本次执行 --version 和 app-server --help。使用应用数据目录，不读取登录凭据或发送项目资料。") {
		return "", errors.New("未授权执行")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Dir = s.dataDir
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	version, err := run("--version")
	if err != nil || !strings.HasPrefix(version, "codex-cli ") {
		return "", errors.New("Codex 无法启动，请检查可执行文件和版本")
	}
	help, err := run("app-server", "--help")
	if err != nil || !strings.Contains(help, "--stdio") {
		return version + " · 请升级到支持 App Server stdio 的版本", nil
	}
	return s.probeServer(ctx, path, version)
}
