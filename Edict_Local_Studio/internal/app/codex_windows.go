package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

// probeServer negotiates only metadata. The installed protocol's readOnly policy
// cannot mediate each read, so the client never requests thread/start or turn/start.
func (s *Service) probeServer(ctx context.Context, path, version string) (string, error) {
	dir, err := os.MkdirTemp(s.configDir, "codex-probe-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(dir)
	if !s.consent(ctx, "Codex App Server · 单次连接", path+" · "+dir, "启动 app-server --stdio，查询登录状态和可用模型，可能连接账户服务。不会提交项目或创建执行任务。") {
		return "", errors.New("未授权连接")
	}
	cmd := exec.CommandContext(ctx, path, "app-server", "--stdio")
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err = cmd.Start(); err != nil {
		return "", err
	}
	defer func() { in.Close(); cmd.Process.Kill(); cmd.Wait() }()
	send := json.NewEncoder(in)
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 4096), 4<<20)
	call := func(id int, method string, params any, dst any) error {
		if err := send.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
			return err
		}
		for scan.Scan() {
			var msg struct {
				ID     *int
				Method string
				Result json.RawMessage
				Error  json.RawMessage
			}
			if json.Unmarshal(scan.Bytes(), &msg) != nil {
				return errors.New("App Server 响应格式不兼容")
			}
			if msg.ID == nil {
				continue
			}
			if msg.Method != "" || *msg.ID != id || len(msg.Error) > 0 || json.Unmarshal(msg.Result, dst) != nil {
				return errors.New("App Server 检测未通过，已停止于 " + method)
			}
			return nil
		}
		return errors.New("App Server 已停止或超时，请检查版本和登录状态")
	}
	var init struct{ UserAgent string }
	if err = call(1, "initialize", map[string]any{"clientInfo": map[string]string{"name": "edict_local_studio", "version": "0.6.5"}}, &init); err != nil {
		return "", err
	}
	if init.UserAgent == "" {
		return "", errors.New("无法识别 App Server 版本")
	}
	if err = send.Encode(map[string]string{"method": "initialized"}); err != nil {
		return "", err
	}
	var account struct{ Account *struct{ Type string } }
	if err = call(2, "account/read", map[string]bool{"refreshToken": false}, &account); err != nil {
		return "", err
	}
	if account.Account == nil {
		return version + " · 未登录，请在终端执行 codex login 后重试", nil
	}
	var models struct{ Data []struct{ ID string } }
	if err = call(3, "model/list", map[string]int{"limit": 20}, &models); err != nil {
		return "", err
	}
	names := []string{}
	for _, m := range models.Data {
		names = append(names, m.ID)
	}
	return version + " · App Server 已连接 · " + account.Account.Type + " · 可用模型：" + strings.Join(names, "、") + "。当前适配器无法逐次拦截读取和命令，已断开，未提交任务。", nil
}
