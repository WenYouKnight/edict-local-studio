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
	"regexp"
	"strings"
	"syscall"
	"time"
)

type cappedOutput struct{ bytes.Buffer }

func (b *cappedOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 128<<10 {
		return 0, errors.New("摘要超过 128 KiB")
	}
	return b.Buffer.Write(p)
}

func (s *Service) GitSummary(ctx context.Context, projectID, folderID string, revision int) (string, error) {
	p, err := s.flowProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	var dir string
	for _, f := range p.Folders {
		if f.ID == folderID && f.Revision == revision {
			dir = f.Path
		}
	}
	if dir == "" {
		return "", errors.New("目录已变更，请刷新")
	}
	git, err := exec.LookPath("git.exe")
	if err != nil {
		return "", errors.New("找不到 Git，请检查 PATH")
	}
	if !s.consent(ctx, "Git · 单次读取", p.Name+" · "+dir, "读取仓库状态、分支、文本差异及最近五条提交摘要。仅用于本地查看。") {
		return "", errors.New("已拒绝读取")
	}
	verifyFolder := func() error {
		current, e := s.flowProject(ctx, projectID)
		if e != nil {
			return e
		}
		found := false
		for _, f := range current.Folders {
			if f.ID == folderID && f.Revision == revision && f.Path == dir {
				found = true
			} else if rel, err := filepath.Rel(dir, f.Path); err == nil && filepath.IsLocal(rel) {
				return errors.New("仓库包含单独关联的子目录，无法隔离 Git 读取，已停止")
			}
		}
		if !found {
			return errors.New("目录关联已变化，请刷新并重新授权")
		}
		for path := filepath.Join(dir, ".git"); ; path = filepath.Dir(path) {
			info, err := os.Lstat(path)
			if err != nil || !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				return errors.New("请关联独立的 Git 根目录，不支持外部元数据或目录链接")
			}
			if filepath.Dir(path) == path {
				return nil
			}
		}
	}
	if err = verifyFolder(); err != nil {
		return "", err
	}
	run := func(args ...string) (string, error) {
		base := []string{"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.quotepath=false", "-c", "log.showSignature=false"}
		command := append(base, args...)
		if !s.consent(ctx, "Git · 单次执行命令", git+" · "+dir, "仅限可信仓库，Git 可能读取配置或调用过滤器。\n"+strings.Join(command, " ")) {
			return "", errors.New("已拒绝命令")
		}
		if err := verifyFolder(); err != nil {
			return "", err
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, git, command...)
		cmd.Dir = dir
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		for _, v := range os.Environ() {
			if !strings.HasPrefix(strings.ToUpper(v), "GIT_") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=NUL")
		var out cappedOutput
		cmd.Stdout = struct{ io.Writer }{&out}
		if err := cmd.Run(); err != nil {
			return "", errors.New("Git 操作失败或输出过大，请检查仓库、权限和提交状态")
		}
		return strings.TrimSpace(out.String()), nil
	}
	root, err := run("rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Clean(root), filepath.Clean(dir)) {
		return "", errors.New("实际仓库根目录与授权路径不一致")
	}
	status, err := run("status", "--short", "--branch", "--ignore-submodules=all")
	if err != nil {
		return "", err
	}
	summary := []string{dir, status}
	for _, staged := range []bool{false, true} {
		args := []string{"diff", "--stat", "--no-ext-diff", "--no-textconv", "--ignore-submodules=all"}
		label := "未暂存"
		if staged {
			args = append(args, "--cached")
			label = "已暂存"
		}
		stats, err := run(args...)
		if err != nil {
			return "", err
		}
		if stats != "" {
			summary = append(summary, label, stats)
			args[1] = "--patch"
			patch, e := run(append(args, "--no-color")...)
			if e != nil {
				return "", e
			} else {
				summary = append(summary, patch)
			}
		}
	}
	if !strings.Contains(status, "No commits yet") {
		log, err := run("log", "-5", "--oneline", "--no-decorate")
		if err != nil {
			return "", err
		}
		summary = append(summary, "最近提交", log)
	}
	if err = verifyFolder(); err != nil {
		return "", err
	}
	return strings.Join(summary, "\n"), nil
}

func (s *Service) FigmaNode(ctx context.Context, key, node, token string) (string, error) {
	node = strings.ReplaceAll(node, "-", ":")
	if !regexp.MustCompile("^[A-Za-z0-9]{1,128}$").MatchString(key) || !regexp.MustCompile("^[0-9]+:[0-9]+$").MatchString(node) || strings.TrimSpace(token) == "" {
		return "", errors.New("请核对文件 Key、节点 ID 和一次性使用的访问令牌")
	}
	endpoint := "https://api.figma.com/v1/files/" + key + "/nodes?depth=1&ids=" + url.QueryEscape(node)
	if !s.consent(ctx, "Figma · 单次读取", endpoint, "仅向上述地址发送访问令牌并读取节点与一级子项，不保存令牌，不修改设计稿。") {
		return "", errors.New("已拒绝连接")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Figma-Token", token)
	client := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("连接 Figma 失败")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("Figma 返回 HTTP %d，请检查读取权限和限额", res.StatusCode)
	}
	var reply struct {
		Nodes map[string]struct {
			Document struct {
				ID, Name, Type string
				Children       []struct{ Name string }
			}
		}
	}
	if json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&reply) != nil {
		return "", errors.New("节点过大或无法解析")
	}
	d := reply.Nodes[node].Document
	if d.ID != node {
		return "", errors.New("找不到选定节点")
	}
	lines := []string{"https://www.figma.com/design/" + key + "/?node-id=" + strings.ReplaceAll(node, ":", "-"), node + " · " + d.Type + " · " + d.Name}
	for i, c := range d.Children {
		if i == 30 {
			lines = append(lines, "仅显示前 30 项")
			break
		}
		lines = append(lines, c.Name)
	}
	return strings.ReplaceAll(strings.Join(lines, "\n"), token, "[已隐藏]"), nil
}
