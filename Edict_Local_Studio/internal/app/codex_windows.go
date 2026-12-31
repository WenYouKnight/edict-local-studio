package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

type codexClient struct {
	send *json.Encoder
	scan *bufio.Scanner
}

type codexImage struct {
	Path string
}

func withCodex(ctx context.Context, path, dir string, run func(codexClient) (string, error)) (string, error) {
	cmd := exec.CommandContext(ctx, path, "app-server", "--stdio")
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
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
		if stderr.Len() > 0 {
			return "", fmt.Errorf("%w · App Server：%s", err, strings.TrimSpace(stderr.String()))
		}
		return "", err
	}
	if init.UserAgent == "" {
		return "", errors.New("无法识别 App Server 版本")
	}
	if err = send.Encode(map[string]string{"method": "initialized"}); err != nil {
		return "", err
	}
	result, err := run(c)
	if err != nil && stderr.Len() > 0 {
		return "", fmt.Errorf("%w · App Server：%s", err, strings.TrimSpace(stderr.String()))
	}
	return result, err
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

func (c codexClient) turn(thread, prompt string, images ...codexImage) (string, error) {
	var start struct{ Turn struct{ ID string } }
	input := []any{map[string]string{"type": "text", "text": prompt}}
	for _, image := range images {
		if strings.TrimSpace(image.Path) != "" {
			input = append(input, map[string]string{"type": "localImage", "path": image.Path})
		}
	}
	err := c.call(3, "turn/start", map[string]any{"threadId": thread, "input": input}, &start)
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
	return s.runCodex(ctx, prompt, nil)
}

// RunCodexWithAttachments sends approved image attachments from the selected project to the current CC Switch service.
func (s *Service) RunCodexWithAttachments(ctx context.Context, prompt, projectID string, attachmentIDs []string) (string, error) {
	images, err := s.imageInputs(ctx, projectID, attachmentIDs)
	if err != nil {
		return "", err
	}
	return s.runCodex(ctx, prompt, images)
}

func (s *Service) imageInputs(ctx context.Context, projectID string, ids []string) ([]codexImage, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	allowed := map[string]bool{}
	for _, id := range ids {
		if strings.TrimSpace(id) != "" {
			allowed[strings.TrimSpace(id)] = true
		}
	}
	attachments, err := s.store.ListAttachments(ctx, projectID)
	if err != nil {
		return nil, err
	}
	images := make([]codexImage, 0, len(allowed))
	found := make(map[string]bool, len(allowed))
	for _, attachment := range attachments {
		if !allowed[attachment.ID] {
			continue
		}
		found[attachment.ID] = true
		if !strings.HasPrefix(strings.ToLower(attachment.MimeType), "image/") {
			continue
		}
		if err := s.store.CheckAttachmentPath(projectID, attachment.StoragePath); err != nil {
			return nil, errors.New("图片附件原件缺失或路径无效，请重新添加：" + attachment.Name)
		}
		images = append(images, codexImage{Path: attachment.StoragePath})
	}
	if len(found) != len(allowed) {
		return nil, errors.New("部分附件不属于当前项目或已被移除，请刷新附件清单后重试")
	}
	return images, nil
}

func (s *Service) runCodex(ctx context.Context, prompt string, images []codexImage) (string, error) {
	return s.runTextSession(ctx, prompt, images, "", func(c codexClient) (string, error) {
		id, err := c.thread()
		if err != nil {
			return "", err
		}
		return c.turn(id, prompt, images...)
	})
}

// DraftRequirement requests one approval for drafting and independent review.
// Results are draft, review and an optional review error so retries can keep the draft.
func (s *Service) DraftRequirement(ctx context.Context, projectID string, ids, folders []string, prompt, goal, title, summary, existing string) ([]string, error) {
	project, err := s.flowProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	images, err := s.imageInputs(ctx, projectID, ids)
	if err != nil {
		return nil, err
	}
	var draft string
	notice := fmt.Sprintf("仅本次编写《%s》和独立审议，最多两次模型请求，可能分别计费。将发送项目说明、目标和所选资料，审议时还会发送生成的草稿。通过后仅保存为草稿。", title)
	if existing != "" {
		notice = "仅本次审议，发送目标、标题、草稿和所选资料，一次请求，可能计费。"
	}
	var areas []workArea
	if len(folders) > 0 {
		areas, err = selectAreas(project.Folders, nil, folders, true)
		if err != nil {
			return nil, err
		}
		notice += "\n允许只读扫描以下目录，向当前服务发送目录名称、相对路径和选取的源码片段（可能含敏感信息）。不写入、不执行项目。"
		for _, a := range areas {
			notice += "\n" + a.folder.Name + " · " + a.folder.Path
		}
	}
	review, err := s.runTextSession(ctx, prompt, images, notice, func(c codexClient) (string, error) {
		verify := func() error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			current, e := s.flowProject(ctx, projectID)
			if e != nil || !slices.Equal(current.Folders, project.Folders) {
				return errors.New("项目目录已变化，请重新选择")
			}
			return nil
		}
		if err := verify(); err != nil {
			return "", err
		}
		if len(areas) > 0 {
			evidence, e := requirementEvidence(ctx, areas, project.Folders, goal)
			if e != nil {
				return "", e
			}
			prompt += evidence
			summary += evidence
		}
		if len(prompt) > 256<<10 {
			return "", errors.New("输入超过 256 KiB，请减少资料")
		}
		send := func(role, input string) (string, error) {
			if err := verify(); err != nil {
				return "", err
			}
			id, e := c.startThread(role)
			if e != nil {
				return "", e
			}
			return c.turn(id, input, images...)
		}
		if existing != "" {
			draft = existing
			return reviewRequirement(existing, goal, title, summary, send)
		}
		return draftAndReview(ctx, &draft, prompt, goal, title, summary, send)
	})
	if err != nil {
		if draft == "" {
			return nil, err
		}
		return []string{draft, "", err.Error()}, nil
	}
	return []string{draft, review, ""}, nil
}

func draftAndReview(ctx context.Context, draft *string, prompt, goal, title, summary string, send func(string, string) (string, error)) (string, error) {
	body, err := send("根据用户目标起草需求规格。仅使用已提供的资料。", prompt)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(body) == "" {
		return "", errors.New("模型未返回正文")
	}
	*draft = body
	if err = ctx.Err(); err != nil {
		return "", err
	}
	return reviewRequirement(body, goal, title, summary, send)
}

func reviewRequirement(body, goal, title, summary string, send func(string, string) (string, error)) (string, error) {
	input := strings.Join([]string{"用户目标：" + goal, "文档标题：" + title, "文档正文：" + body, "附件摘要：" + summary}, "\n")
	if len(input) > 256<<10 {
		return "", errors.New("审议内容超过 256 KiB，请精简后重新审议")
	}
	return send("你是门下省独立审议官。只审议需求文档与目标的一致性、必要性、范围、遗漏、冲突和验收可检查性。第一行只能写通过或退回，后续列出问题和修改建议。不得替用户做业务决定或声称读取了源码。", input)
}

func (s *Service) runTextSession(ctx context.Context, prompt string, images []codexImage, scope string, run func(codexClient) (string, error)) (string, error) {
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
			return "", errors.New("当前 CC Switch 已启用「" + switchInfo.tool + " · " + switchInfo.provider + "」，工作台暂未提供该服务的执行适配器。请在 CC Switch 中切换到已支持的服务后重试")
		}
	}
	path := findCodex()
	if path == "" {
		return "", errors.New("未找到本机 Codex，请安装桌面版后重试")
	}
	notice := "沿用 CC Switch 当前启用的 Codex 服务「" + switchInfo.provider + "」。"
	mediaNotice := "模型只能处理提供的内容，禁止调用工具。"
	if len(images) > 0 {
		mediaNotice = fmt.Sprintf("将同时发送 %d 个已确认的本地图片附件，禁止调用工具。", len(images))
	}
	purpose := "交给 Codex 执行"
	if scope != "" {
		purpose = "需求起草与审议 · 仅本次"
		if strings.HasPrefix(scope, "页面原型") {
			purpose = "生成页面原型 · 仅本次"
		}
		notice += "\n" + scope
	}
	if !s.consent(ctx, purpose, path, notice+"\n将输入内容发送给当前模型，可能消耗额度。"+mediaNotice) {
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
	result, err := withCodex(ctx, path, dir, run)
	if ctx.Err() != nil {
		return "", errors.New("执行已停止或超时，可重试")
	}
	return result, err
}
