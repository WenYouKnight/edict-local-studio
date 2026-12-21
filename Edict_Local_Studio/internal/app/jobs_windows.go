package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

type jobKey struct {
	Ref      store.JobRef
	Provider string
}

func (s *Service) Jobs(ctx context.Context, id string, version int) ([]store.Job, error) {
	return s.store.Jobs(ctx, id, version)
}
func (s *Service) AddJob(ctx context.Context, id string, version int, goal string, deps []int) error {
	return s.store.AddJob(ctx, id, version, goal, deps)
}
func (s *Service) jobRole(ctx context.Context, name string) (store.Role, error) {
	roles, err := s.store.Roles(ctx)
	if err != nil {
		return store.Role{}, err
	}
	for _, role := range roles {
		if role.Name == name {
			return role, nil
		}
	}
	return store.Role{}, errors.New("请选择已保存的角色")
}
func (s *Service) PreviewJob(ctx context.Context, r store.JobRef, name string) (string, error) {
	role, err := s.jobRole(ctx, name)
	if err != nil {
		return "", err
	}
	prompt, _, err := s.store.JobPrompt(ctx, r, role, "", "")
	return prompt, err
}

func (s *Service) stopJobs(match func(jobKey) bool) {
	s.running.Range(func(key, value any) bool {
		if k, ok := key.(jobKey); ok && match(k) {
			value.(context.CancelFunc)()
		}
		return true
	})
}
func (s *Service) StopJob(r store.JobRef) {
	s.stopJobs(func(k jobKey) bool { return k.Ref == r })
}

func (s *Service) RunJob(ctx context.Context, r store.JobRef, name string, m Model, preview string) error {
	if strings.TrimSpace(preview) == "" {
		return errors.New("请先核对发送文本")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	key := jobKey{r, m.Provider}
	if _, loaded := s.running.LoadOrStore(key, cancel); loaded {
		return errors.New("该请求已在处理")
	}
	defer s.running.Delete(key)
	endpoint, err := url.Parse(m.Endpoint)
	if err != nil || endpoint.Host == "" {
		return errors.New("请选择有效模型")
	}
	p, err := s.profile(m.Provider)
	if err != nil || p.Model != m {
		return errors.New("请重新加载模型配置")
	}
	scope := fmt.Sprintf("计划 v%d · 子任务 #%d · %s · %s / %s · %s", r.Version, r.Number, name, m.Provider, m.Name, endpoint.Host)
	if !s.consent(ctx, "子任务单次发送", scope, fmt.Sprintf("%s\n发送已预览的 %d 字节文本以生成建议，可能产生费用。回复存入本地计划并随备份导出。无命令或项目文件权限。", m.Endpoint, len(preview))) {
		return errors.New("未授权，未发送")
	}
	role, err := s.jobRole(ctx, name)
	if err != nil {
		return err
	}
	prompt, attempt, err := s.store.JobPrompt(ctx, r, role, m.Provider+" / "+m.Name, preview)
	if err != nil {
		return err
	}
	body, requestErr := chat(ctx, p, prompt)
	state := "已完成"
	if requestErr != nil {
		state = "失败"
	}
	if ctx.Err() != nil {
		state = "已停止"
		requestErr = ctx.Err()
	}
	if err = s.store.FinishJob(context.WithoutCancel(ctx), r, attempt, body, state); err != nil {
		return err
	}
	return requestErr
}
