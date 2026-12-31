package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

const feishuAPIBase = "https://open.feishu.cn"

type feishuConfig struct {
	AppID     string `json:"appId"`
	AppSecret string `json:"appSecret"`
	OpenID    string `json:"openId"`
}

// FeishuConfigStatus omits the saved secret.
type FeishuConfigStatus struct {
	Configured bool   `json:"configured"`
	AppID      string `json:"appId"`
	OpenID     string `json:"openId"`
}

func (s *Service) feishuConfigPath() string { return filepath.Join(s.configDir, "feishu.dpapi") }

// FeishuStatus reports the saved recipient and app ID.
func (s *Service) FeishuStatus() (FeishuConfigStatus, error) {
	c, e := s.readFeishuConfig()
	if os.IsNotExist(e) {
		return FeishuConfigStatus{}, nil
	}
	if e != nil {
		return FeishuConfigStatus{}, e
	}
	return FeishuConfigStatus{Configured: true, AppID: c.AppID, OpenID: c.OpenID}, nil
}

// SaveFeishuConfig protects a single private recipient configuration.
func (s *Service) SaveFeishuConfig(appID, appSecret, openID string) error {
	s.reminderMu.Lock()
	defer s.reminderMu.Unlock()
	appID, appSecret, openID = strings.TrimSpace(appID), strings.TrimSpace(appSecret), strings.TrimSpace(openID)
	for _, v := range []struct {
		name, value string
		max         int
	}{{"应用 ID", appID, 160}, {"应用密钥", appSecret, 512}, {"本人 Open ID", openID, 200}} {
		if v.value == "" || len([]rune(v.value)) > v.max || strings.IndexFunc(v.value, unicode.IsControl) >= 0 {
			return fmt.Errorf("请填写有效的飞书%s", v.name)
		}
	}
	if !strings.HasPrefix(openID, "ou_") || len(openID) <= 3 {
		return errors.New("请复制本人以 ou_ 开头的 Open ID")
	}
	plain, e := json.Marshal(feishuConfig{AppID: appID, AppSecret: appSecret, OpenID: openID})
	if e != nil {
		return e
	}
	encrypted, e := protect(plain, false)
	clear(plain)
	if e != nil {
		return e
	}
	defer clear(encrypted)
	return os.WriteFile(s.feishuConfigPath(), encrypted, 0o600)
}
func (s *Service) readFeishuConfig() (feishuConfig, error) {
	var c feishuConfig
	b, e := os.ReadFile(s.feishuConfigPath())
	if e != nil {
		return c, e
	}
	defer clear(b)
	p, e := protect(b, true)
	if e != nil {
		return c, errors.New("飞书配置无法解密，请重新保存")
	}
	defer clear(p)
	if e = json.Unmarshal(p, &c); e != nil {
		return feishuConfig{}, errors.New("飞书配置无效，请重新保存")
	}
	return c, nil
}

type tokenResponse struct {
	Code  int    `json:"code"`
	Msg   string `json:"msg"`
	Token string `json:"tenant_access_token"`
}
type messageResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

func sendFeishuText(ctx context.Context, client *http.Client, base string, c feishuConfig, text string) error {
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	base = strings.TrimRight(base, "/")
	tokenBody, _ := json.Marshal(map[string]string{"app_id": c.AppID, "app_secret": c.AppSecret})
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, base+"/open-apis/auth/v3/tenant_access_token/internal", bytes.NewReader(tokenBody))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, e := client.Do(req)
	if e != nil {
		return fmt.Errorf("连接飞书失败：%w", e)
	}
	var tr tokenResponse
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return fmt.Errorf("飞书令牌接口返回 HTTP %d", resp.StatusCode)
	}
	e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tr)
	resp.Body.Close()
	if e != nil {
		return errors.New("飞书令牌响应无法解析")
	}
	if tr.Code != 0 || tr.Token == "" {
		return fmt.Errorf("获取飞书访问令牌失败：%s", tr.Msg)
	}
	content, _ := json.Marshal(map[string]string{"text": text})
	body, _ := json.Marshal(map[string]string{"receive_id": c.OpenID, "msg_type": "text", "content": string(content)})
	endpoint := base + "/open-apis/im/v1/messages?receive_id_type=" + url.QueryEscape("open_id")
	req, e = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", "Bearer "+tr.Token)
	resp, e = client.Do(req)
	if e != nil {
		return fmt.Errorf("发送飞书私聊失败：%w", e)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("飞书消息接口返回 HTTP %d", resp.StatusCode)
	}
	var mr messageResponse
	if e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&mr); e != nil {
		return errors.New("飞书消息响应无法解析")
	}
	if mr.Code != 0 {
		return fmt.Errorf("发送飞书私聊失败：%s", mr.Msg)
	}
	return nil
}

// TestFeishu sends one explicitly requested setup message to the configured user's Open ID.
func (s *Service) TestFeishu(ctx context.Context) error {
	c, e := s.readFeishuConfig()
	if e != nil {
		return e
	}
	err := sendFeishuText(ctx, &http.Client{Timeout: 12 * time.Second}, feishuAPIBase, c, "Edict 项目排期提醒已连接。后续提醒将只发送给你本人。")

	if logErr := s.store.LogDelivery(ctx, "", "test", "测试私聊", failureLabel(err)); logErr != nil {
		return errors.Join(err, logErr)
	}
	return err
}

// ReminderRules selects individual notifications or one daily summary.
type ReminderRules struct {
	Enabled   bool `json:"enabled"`
	LeadDays  int  `json:"leadDays"`
	ThreeDays bool `json:"threeDays"`
	Tomorrow  bool `json:"tomorrow"`
	Today     bool `json:"today"`
	Overdue   bool `json:"overdue"`
	StaleDays int  `json:"staleDays"`
	Blocked   bool `json:"blocked"`
	Review    bool `json:"review"`
	Digest    bool `json:"digest"`
	Hour      int  `json:"hour"`
}

func defaultRules() ReminderRules {
	return ReminderRules{Enabled: true, LeadDays: 5, Tomorrow: true, Today: true, Overdue: true, Hour: 9}
}
func (r ReminderRules) validate() error {
	if r.LeadDays < 2 || r.LeadDays > 90 || r.StaleDays < 0 || r.StaleDays > 90 || r.Hour < 0 || r.Hour > 23 {
		return errors.New("提前天数为 2–90，未更新天数为 0–90，汇总小时为 0–23")
	}
	return nil
}

// ReminderSettings loads this installation's preferences, preserving legacy defaults.
func (s *Service) ReminderSettings() (ReminderRules, error) {
	r := defaultRules()
	b, err := os.ReadFile(filepath.Join(s.configDir, "reminders.json"))
	if os.IsNotExist(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(b, &r); err != nil {
		return r, err
	}
	return r, r.validate()
}

// SaveReminderSettings stores non-secret preferences independently of credentials.
func (s *Service) SaveReminderSettings(r ReminderRules) error {
	if err := r.validate(); err != nil {
		return err
	}
	s.reminderMu.Lock()
	defer s.reminderMu.Unlock()
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.configDir, "reminders.json"), data, 0600)
}

func calendarDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
func reminderFor(item store.ScheduleItem, today time.Time) (string, string, bool) {
	return defaultRules().match(item, today)
}
func (r ReminderRules) match(item store.ScheduleItem, today time.Time) (string, string, bool) {
	if !r.Enabled || item.Status == "completed" {
		return "", "", false
	}
	due, err := time.Parse(time.DateOnly, item.DueDate)
	if err != nil {
		return "", "", false
	}
	days := int(due.Sub(calendarDay(today)).Hours() / 24)
	date := today.Format(time.DateOnly)
	key, timing := "", ""
	switch {
	case days < 0 && r.Overdue:
		key = "overdue:" + date
		timing = fmt.Sprintf("已逾期 %d 天", -days)
	case days == 0 && r.Today:
		key = "due:" + item.DueDate
		timing = "今天截止"
	case days == 1 && r.Tomorrow:
		key = "before1:" + item.DueDate
		timing = "明天截止"
	case days >= 2 && days <= r.LeadDays:
		threshold := r.LeadDays
		if r.ThreeDays && days <= 3 {
			threshold = 3
		}
		key = fmt.Sprintf("before%d:%s", threshold, item.DueDate)
		timing = fmt.Sprintf("还有 %d 天截止", days)
	}
	updated, err := time.Parse(time.RFC3339Nano, item.ProgressAt)
	stale := r.StaleDays > 0 && err == nil && calendarDay(today).Sub(calendarDay(updated.In(today.Location()))) >= time.Duration(r.StaleDays)*24*time.Hour
	if item.Status == "review" && r.Review || item.Status == "blocked" && r.Blocked {
		// A new review or blocker must not be suppressed by an earlier deadline notice.
		key += ":" + item.Status + ":" + item.ProgressAt
	}
	if stale {
		key += ":stale:" + date
		if timing != "" {
			timing += " · "
		}
		timing += fmt.Sprintf("至少 %d 天未更新，请跟进", r.StaleDays)
	}
	if key == "" {
		return "", "", false
	}
	if timing != "" {
		timing = "（" + timing + "）"
	}
	status := map[string]string{"planned": "待开始", "in_progress": "开发中", "testing": "测试中", "review": "待验收", "blocked": "受阻"}[item.Status]
	progress := item.Progress
	if progress == "" {
		progress = "暂无"
	}
	role := item.MemberRole
	if role != "" {
		role = "（" + role + "）"
	}
	return key, fmt.Sprintf("项目：%s\n需求：%s\n需求人：%s\n负责人：%s%s\n截止日期：%s%s\n状态：%s\n最新进度：%s", item.ProjectName, item.DocumentTitle, item.Requester, item.MemberName, role, item.DueDate, timing, status, progress), true
}

func failureLabel(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case strings.Contains(err.Error(), "令牌"):
		return "认证失败，请检查应用凭证和网络"
	case strings.Contains(err.Error(), "接口返回"), strings.Contains(err.Error(), "私聊失败"):
		return "私聊失败，请检查网络、机器人权限及本人 Open ID"
	default:
		return "连接失败，请检查网络后重试"
	}
}

type notice struct{ id, key, title, body string }

func (r ReminderRules) notices(items []store.ScheduleItem, now time.Time) []notice {
	if !r.Enabled || r.Digest && now.Hour() < r.Hour {
		return nil
	}
	var list []notice
	for _, x := range items {
		key, body, ok := r.match(x, now)
		if !ok {
			continue
		}
		list = append(list, notice{x.ID, key, x.ProjectName + " · " + x.DocumentTitle, "项目排期提醒\n" + body})
	}
	if !r.Digest || len(list) == 0 {
		return list
	}
	title := fmt.Sprintf("排期日报 · %s · %d 项", now.Format(time.DateOnly), len(list))
	var b strings.Builder
	b.WriteString(title)
	for i, n := range list {
		line := strings.TrimPrefix(n.body, "项目排期提醒\n")
		if len([]rune(line)) > 320 {
			line = string([]rune(line)[:320]) + "…"
		}
		if b.Len()+len(line) > 24000 {
			fmt.Fprintf(&b, "\n另有 %d 项，请打开项目排期查看", len(list)-i)
			break
		}
		b.WriteString("\n\n" + line)
	}
	return []notice{{"", "digest:" + now.Format(time.DateOnly), title, b.String()}}
}

// RetryScheduleReminders rechecks eligible unsent reminders using current data.
func (s *Service) RetryScheduleReminders(ctx context.Context) (int, error) {
	if !s.reminderMu.TryLock() {
		return 0, errors.New("正在检查提醒，请稍后再试")
	}
	defer s.reminderMu.Unlock()
	c, err := s.readFeishuConfig()
	if err != nil {
		return 0, err
	}
	r, err := s.ReminderSettings()
	if err != nil {
		return 0, err
	}
	items, err := s.store.ListSchedule(ctx, "")
	if err != nil {
		return 0, err
	}
	client := &http.Client{Timeout: 12 * time.Second}
	return s.deliver(ctx, r.notices(items, time.Now()), func(text string) error { return sendFeishuText(ctx, client, feishuAPIBase, c, text) })
}

func (s *Service) deliver(ctx context.Context, list []notice, send func(string) error) (int, error) {
	count, failed := 0, 0
	for _, n := range list {
		if ctx.Err() != nil {
			return count, ctx.Err()
		}
		var sent bool
		var err error
		if n.id == "" {
			sent, err = s.store.DigestSent(ctx, n.key)
		} else {
			sent, err = s.store.ScheduleReminderSent(ctx, n.id, n.key)
		}
		if err != nil {
			return count, err
		}
		if sent {
			continue
		}
		err = send(n.body)
		if e := s.store.LogDelivery(context.WithoutCancel(ctx), n.id, n.key, n.title, failureLabel(err)); e != nil {
			return count, e
		}
		if err != nil {
			failed++
		} else {
			count++
		}
	}
	if failed > 0 {
		return count, fmt.Errorf("已发送 %d 条，失败 %d 条，请查看发送记录", count, failed)
	}
	return count, nil
}
func (s *Service) startScheduleReminderLoop() {
	ctx, cancel := context.WithCancel(context.Background())
	s.reminderCancel = cancel
	s.reminderWG.Add(1)
	go func() {
		defer s.reminderWG.Done()
		_, _ = s.RetryScheduleReminders(ctx)
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = s.RetryScheduleReminders(ctx)
			}
		}
	}()
}
