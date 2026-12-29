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
	"time"
)

type codexClient struct {
	send *json.Encoder
	scan *bufio.Scanner
}

func withCodex(ctx context.Context, path, dir string, run func(codexClient) (string, error)) (string, error) {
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
	c := codexClient{send, scan}
	var init struct{ UserAgent string }
	if err = c.call(1, "initialize", map[string]any{"capabilities": map[string]bool{"experimentalApi": true}, "clientInfo": map[string]string{"name": "edict_local_studio", "version": "0.6.9"}}, &init); err != nil {
		return "", err
	}
	if init.UserAgent == "" {
		return "", errors.New("无法识别 App Server 版本")
	}
	if err = send.Encode(map[string]string{"method": "initialized"}); err != nil {
		return "", err
	}
	return run(c)
}

func (c codexClient) call(id int, method string, params any, dst any) error {
	if err := c.send.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return err
	}
	for c.scan.Scan() {
		var msg struct {
			ID     *int
			Method string
			Result json.RawMessage
			Error  json.RawMessage
		}
		if json.Unmarshal(c.scan.Bytes(), &msg) != nil {
			return errors.New("App Server 响应格式不兼容")
		}
		if msg.ID == nil {
			continue
		}
		if len(msg.Error) > 0 {
			var detail struct{ Message string }
			if json.Unmarshal(msg.Error, &detail) == nil && detail.Message != "" {
				return errors.New("Codex " + method + " · " + detail.Message)
			}
			return errors.New("Codex 请求失败 " + method)
		}
		if msg.Method != "" || *msg.ID != id || json.Unmarshal(msg.Result, dst) != nil {
			return errors.New("Codex 返回了不兼容的响应 " + method)
		}
		return nil
	}
	return errors.New("App Server 已停止或超时，请检查版本和登录状态")
}

func (s *Service) probeServer(ctx context.Context, path, version string) (string, error) {
	dir, err := os.MkdirTemp(s.configDir, "codex-probe-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(dir)
	if !s.consent(ctx, "Codex App Server · 单次连接", path+" · "+dir, "启动 app-server --stdio，查询登录状态和可用模型，可能连接账户服务。不会提交项目或创建执行任务。") {
		return "", errors.New("未授权连接")
	}
	return withCodex(ctx, path, dir, func(c codexClient) (string, error) {
		var account struct{ Account *struct{ Type string } }
		if err = c.call(2, "account/read", map[string]bool{"refreshToken": false}, &account); err != nil {
			return "", err
		}
		if account.Account == nil {
			return version + " · 已连接，未返回账户信息。可直接尝试执行。", nil
		}
		var models struct{ Data []struct{ ID string } }
		if err = c.call(3, "model/list", map[string]int{"limit": 20}, &models); err != nil {
			return "", err
		}
		names := []string{}
		for _, m := range models.Data {
			names = append(names, m.ID)
		}
		return version + " · App Server 已连接 · " + account.Account.Type + " · 可用模型：" + strings.Join(names, "、") + "。未提交任务。", nil
	})
}

func (c codexClient) thread() (string, error) {
	return c.startThread("仅根据输入完成文本任务。涉及开发实现时先输出需求规格草稿，列明验收条件和待确认事项。不得声称已读项目、修改文件或运行测试。")
}

func (c codexClient) startThread(instructions string) (string, error) {
	var r struct {
		Thread               struct{ ID string }
		IsolatedDynamicTools bool
	}
	err := c.call(2, "thread/start", map[string]any{
		"ephemeral": true, "isolatedDynamicTools": true, "dynamicTools": []any{}, "environments": []any{},
		"sandbox": "read-only", "approvalPolicy": "never",
		"baseInstructions":      "你是研发工作台的文本助手。根据用户明确提供的信息回答，缺失的信息标记为待确认。",
		"developerInstructions": instructions,
	}, &r)
	if err != nil {
		return "", err
	}
	if !r.IsolatedDynamicTools || r.Thread.ID == "" {
		return "", errors.New("此版本未确认工具隔离，未发送指令")
	}
	return r.Thread.ID, nil
}

func (c codexClient) turn(thread, prompt string) (string, error) {
	var start struct{ Turn struct{ ID string } }
	err := c.call(3, "turn/start", map[string]any{"threadId": thread, "input": []any{map[string]string{"type": "text", "text": prompt}}}, &start)
	if err != nil {
		return "", err
	}
	if start.Turn.ID == "" {
		return "", errors.New("Codex 未接受指令")
	}
	var answer string
	for c.scan.Scan() {
		var event struct {
			ID     json.RawMessage
			Method string
			Params struct {
				ThreadID, TurnID string
				Item             struct{ Type, Text, Phase string }
				Turn             struct {
					ID, Status string
					Error      *struct{ Message string }
				}
			}
		}
		if json.Unmarshal(c.scan.Bytes(), &event) != nil || len(event.ID) > 0 {
			return "", errors.New("收到额外请求或不兼容的消息，已停止")
		}
		p := event.Params
		if p.ThreadID != thread {
			continue
		}
		switch event.Method {
		case "item/completed":
			if p.TurnID == start.Turn.ID && p.Item.Type == "agentMessage" && (p.Item.Phase == "" || p.Item.Phase == "final_answer") {
				answer = strings.TrimSpace(p.Item.Text)
			}
		case "turn/completed":
			if p.Turn.ID != start.Turn.ID {
				continue
			}
			if p.Turn.Status == "completed" && answer != "" {
				return answer, nil
			}
			if p.Turn.Error != nil {
				return "", errors.New("Codex 执行失败：" + p.Turn.Error.Message)
			}
			return "", errors.New("Codex 未完成或没有返回正文，请重试")
		}
	}
	return "", errors.New("Codex 连接已中断，未收到完整结果")
}

func (s *Service) RunCodex(ctx context.Context, prompt string) (string, error) {
	if strings.TrimSpace(prompt) == "" || len(prompt) > 256<<10 {
		return "", errors.New("请输入 256 KiB 以内的指令")
	}
	switchInfo := s.ccSwitchInfo()
	switch switchInfo.status {
	case "install":
		return "", errors.New("未检测到 CC Switch，请先安装并启用要使用的服务")
	case "configure":
		return "", errors.New("请先在 CC Switch 中选择并启用服务。工作台不会复制或要求再次填写它的 API Key")
	case "ready":
		if !switchInfo.codex {
			return "", errors.New("当前 CC Switch 已启用「" + switchInfo.tool + " · " + switchInfo.provider + "」，工作台暂未提供该服务的 Codex 执行适配器。请在高级设置中选择已配置的文本模型，或切换 CC Switch 到 Codex 服务")
		}
	}
	path := findCodex()
	if path == "" {
		return "", errors.New("未找到本机 Codex，请安装桌面版后重试")
	}
	notice := "沿用 CC Switch 当前启用的 Codex 服务「" + switchInfo.provider + "」。"
	if !s.consent(ctx, "交给 Codex 执行", path, notice+"\n将输入内容发送给当前模型，可能消耗额度。只处理文本，禁止工具和项目访问。") {
		return "", errors.New("已取消发送")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if _, busy := s.running.LoadOrStore("Codex", cancel); busy {
		return "", errors.New("已有 Codex 任务运行中")
	}
	defer s.running.Delete("Codex")
	dir, err := os.MkdirTemp(s.configDir, "codex-text-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	result, err := withCodex(ctx, path, dir, func(c codexClient) (string, error) {
		id, err := c.thread()
		if err != nil {
			return "", err
		}
		return c.turn(id, prompt)
	})
	if ctx.Err() != nil {
		return "", errors.New("执行已停止或超时，可重试")
	}
	return result, err
}
