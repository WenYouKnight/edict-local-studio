package app

import (
	"context"
	"encoding/json"
	"github.com/WenYouKnight/edict-local-studio/internal/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFeishuConfigIsEncryptedAndStatusDoesNotExposeSecret(t *testing.T) {
	dir := t.TempDir()
	s := &Service{configDir: dir}
	if err := s.SaveFeishuConfig("cli_app", "never-log-this-secret", "ou_user"); err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join(dir, "feishu.dpapi"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "never-log-this-secret") {
		t.Fatal("plaintext app secret persisted")
	}
	status, err := s.FeishuStatus()
	if err != nil {
		t.Fatal(err)
	}
	if !status.Configured || status.AppID != "cli_app" || status.OpenID != "ou_user" {
		t.Fatalf("unexpected safe status: %#v", status)
	}
	if strings.Contains(strings.ToLower(strings.Join([]string{status.AppID, status.OpenID}, " ")), "secret") {
		t.Fatal("secret leaked through status")
	}
	config, err := s.readFeishuConfig()
	if err != nil || config.AppSecret != "never-log-this-secret" {
		t.Fatalf("encrypted config did not round-trip: %#v %v", config, err)
	}
}

func TestFeishuMessageUsesOpenIDAndTenantToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["app_id"] != "app" || body["app_secret"] != "secret" {
				t.Errorf("invalid token body: %#v, %v", body, err)
			}
			_, _ = w.Write([]byte("{\"code\":0,\"tenant_access_token\":\"tenant-token\"}"))
		case "/open-apis/im/v1/messages":
			if r.URL.Query().Get("receive_id_type") != "open_id" || r.Header.Get("Authorization") != "Bearer tenant-token" {
				t.Errorf("unexpected message request: %#v", r)
			}
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["receive_id"] != "ou_user" {
				t.Errorf("message was not directed to configured user: %#v, %v", body, err)
			}
			var content map[string]string
			if err := json.Unmarshal([]byte(body["content"]), &content); err != nil || !strings.Contains(content["text"], "需求人：我") {
				t.Errorf("missing schedule detail: %#v, %v", content, err)
			}
			_, _ = w.Write([]byte("{\"code\":0,\"msg\":\"success\"}"))
		default:
			t.Errorf("unexpected endpoint %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	if err := sendFeishuText(context.Background(), server.Client(), server.URL, feishuConfig{AppID: "app", AppSecret: "secret", OpenID: "ou_user"}, "项目排期提醒\n需求人：我"); err != nil {
		t.Fatal(err)
	}
}

func TestReminderForStagesAndCompletion(t *testing.T) {
	today := time.Date(2026, 12, 31, 17, 0, 0, 0, time.Local)
	item := store.ScheduleItem{ProjectName: "项目A", DocumentTitle: "需求", Requester: "我", MemberName: "组员", DueDate: "2027-01-05", Status: "in_progress"}
	key, text, ok := reminderFor(item, today)
	if !ok || key != "before5:2027-01-05" || !strings.Contains(text, "还有 5 天截止") {
		t.Fatalf("unexpected five-day reminder: %q %q %v", key, text, ok)
	}
	item.DueDate = "2026-12-31"
	key, _, ok = reminderFor(item, today)
	if !ok || key != "due:2026-12-31" {
		t.Fatalf("unexpected due reminder key %q", key)
	}
	item.Status = "completed"
	if _, _, ok := reminderFor(item, today); ok {
		t.Fatal("completed schedule generated a reminder")
	}
}

func TestReminderDigestRetryAndRules(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Service{store: db, configDir: t.TempDir()}
	rules, err := s.ReminderSettings()
	if err != nil || rules != defaultRules() {
		t.Fatal(err, rules)
	}
	rules.Digest = true
	rules.Review = true
	rules.StaleDays = 3
	if err = s.SaveReminderSettings(rules); err != nil {
		t.Fatal(err)
	}
	if got, e := s.ReminderSettings(); e != nil || got != rules {
		t.Fatal(got, e)
	}
	now := time.Date(2027, 1, 4, 9, 0, 0, 0, time.Local)
	items := []store.ScheduleItem{{Status: "review", DueDate: "2027-01-31", DocumentTitle: "验收示例"}, {Status: "planned", DueDate: "2027-02-01", ProgressAt: now.AddDate(0, 0, -4).Format(time.RFC3339)}, {Status: "completed", DueDate: "2027-01-03", DocumentTitle: "已结束"}}
	if len(rules.notices(items, now.Add(-time.Minute))) != 0 {
		t.Fatal("early digest")
	}
	list := rules.notices(items, now)
	if len(list) != 1 || !strings.Contains(list[0].body, "验收示例") || !strings.Contains(list[0].body, "未更新") || strings.Contains(list[0].body, "已结束") {
		t.Fatal(list)
	}
	if _, err = s.deliver(ctx, list, func(string) error { return os.ErrPermission }); err == nil {
		t.Fatal("failure ignored")
	}
	calls := 0
	for i := 0; i < 2; i++ {
		if _, err = s.deliver(ctx, list, func(string) error { calls++; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	logs, err := db.ScheduleDeliveries(ctx)
	if err != nil || calls != 1 || len(logs) != 2 || logs[0].Failure != "" || logs[1].Failure == "" {
		t.Fatal(calls, logs, err)
	}
	rules.Hour = 24
	if s.SaveReminderSettings(rules) == nil {
		t.Fatal("invalid hour accepted")
	}
}

func TestReminderStateChangeWithinLeadWindow(t *testing.T) {
	rules := defaultRules()
	rules.Review = true
	rules.StaleDays = 3
	now := time.Date(2027, 1, 10, 10, 0, 0, 0, time.Local)
	item := store.ScheduleItem{Status: "in_progress", DueDate: "2027-01-15", ProgressAt: now.Format(time.RFC3339)}
	before, _, _ := rules.match(item, now)
	item.Status = "review"
	review, _, ok := rules.match(item, now)
	if !ok || review == before {
		t.Fatal("review suppressed by deadline")
	}
	stale, _, ok := rules.match(item, now.AddDate(0, 0, 3))
	if !ok || stale == review {
		t.Fatal("stale progress suppressed by review")
	}
}
