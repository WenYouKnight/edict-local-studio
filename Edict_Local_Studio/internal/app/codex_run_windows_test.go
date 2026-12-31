package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WenYouKnight/edict-local-studio/internal/store"
)

func TestCodexTextTurn(t *testing.T) {
	const start = `{"id":3,"result":{"turn":{"id":"a"}}}` + "\n"
	const answer = `{"method":"item/completed","params":{"threadId":"t","turnId":"a","item":{"type":"agentMessage","text":"ok","phase":"final_answer"}}}` + "\n"
	const done = `{"method":"turn/completed","params":{"threadId":"t","turn":{"id":"a","status":"completed"}}}`
	for name, tc := range map[string]struct{ events, want string }{
		"complete":   {start + answer + done, "ok"},
		"truncated":  {start + answer, ""},
		"wrong turn": {start + strings.Replace(answer, "a\"", "b\"", 1) + done, ""},
		"failed":     {start + answer + strings.Replace(done, "completed\"}}", "failed\"}}", 1), ""},
		"approval":   {start + `{"method":"item/commandExecution/requestApproval","id":6}` + "\n" + answer + done, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var buf bytes.Buffer
			c := codexClient{json.NewEncoder(&buf), bufio.NewScanner(strings.NewReader(tc.events))}
			got, err := c.turn("t", "sample")
			if got != tc.want || (err == nil) != (tc.want != "") || !strings.Contains(buf.String(), "turn/start") {
				t.Fatalf("result %q error %v", got, err)
			}
		})
	}
}

func TestCodexImageTurnUsesLocalImageInput(t *testing.T) {
	const events = `{"id":3,"result":{"turn":{"id":"a"}}}` + "\n" + `{"method":"item/completed","params":{"threadId":"t","turnId":"a","item":{"type":"agentMessage","text":"ok","phase":"final_answer"}}}` + "\n" + `{"method":"turn/completed","params":{"threadId":"t","turn":{"id":"a","status":"completed"}}}`
	var buf bytes.Buffer
	c := codexClient{json.NewEncoder(&buf), bufio.NewScanner(strings.NewReader(events))}
	if _, err := c.turn("t", "看图", codexImage{Path: `C:\data\image.png`}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"type":"localImage"`) || !strings.Contains(buf.String(), `C:\\data\\image.png`) {
		t.Fatalf("local image input missing: %s", buf.String())
	}
}

func TestImageInputsAreProjectScoped(t *testing.T) {
	s, err := NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	project, err := s.store.SaveProject(ctx, store.Project{Name: "图片项目"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.store.SaveProject(ctx, store.Project{Name: "其他项目"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "image.png")
	if err = os.WriteFile(path, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	attachment, err := s.store.SaveAttachment(ctx, project.ID, "image.png", "image/png", path, "", 9)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.imageInputs(ctx, project.ID, []string{attachment.ID}); err == nil {
		t.Fatal("image outside the project library should be rejected")
	}
	if err = s.DeleteAttachment(ctx, project.ID, attachment.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal("external image must remain", err)
	}
	attachment, err = s.SaveAttachment(ctx, project.ID, "image.png", "image/png", "c3ludGhldGlj", "")
	if err != nil {
		t.Fatal(err)
	}
	path = attachment.StoragePath
	images, err := s.imageInputs(ctx, project.ID, []string{attachment.ID})
	if err != nil || len(images) != 1 || images[0].Path != path {
		t.Fatalf("current project image = %#v, error %v", images, err)
	}
	if _, err = s.imageInputs(ctx, other.ID, []string{attachment.ID}); err == nil {
		t.Fatal("image from another project should be rejected")
	}
}

func TestDraftAndReview(t *testing.T) {
	for _, mode := range []string{"ok", "cancel", "empty", "oversize", "error"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var draft, first string
			calls := 0
			review, err := draftAndReview(ctx, &draft, "起草", "目标", "标题", "资料", func(role, input string) (string, error) {
				calls++
				if calls == 1 {
					first = role
					if mode == "cancel" {
						cancel()
					}
					if mode == "empty" {
						return " ", nil
					}
					if mode == "oversize" {
						return strings.Repeat("x", 256<<10), nil
					}
					return "正文内容", nil
				}
				if first == role || !strings.Contains(input, "正文内容") || !strings.Contains(input, "资料") {
					t.Fatal("独立审议输入异常")
				}
				if mode == "error" {
					return "", context.DeadlineExceeded
				}
				return "通过", nil
			})
			if mode == "ok" {
				if err != nil || review != "通过" || calls != 2 {
					t.Fatal(review, err, calls)
				}
				return
			}
			if err == nil || review != "" {
				t.Fatal("失败不得通过")
			}
			if mode == "error" {
				if draft != "正文内容" || calls != 2 {
					t.Fatal("应保留草稿")
				}
			} else if calls != 1 {
				t.Fatal("不应发起第二次请求")
			}
		})
	}
}

func TestLocalIsolatedThread(t *testing.T) {
	if os.Getenv("EDICT_TEST_THREAD") != "1" {
		t.Skip("local Codex metadata only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err := withCodex(ctx, findCodex(), t.TempDir(), func(c codexClient) (string, error) {
		return c.thread()
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCodexLiveText(t *testing.T) {
	if os.Getenv("EDICT_TEST_LIVE_TEXT") != "once" {
		t.Skip("requires explicit consent for one live model request")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	answer, err := withCodex(ctx, findCodex(), t.TempDir(), func(c codexClient) (string, error) {
		id, err := c.thread()
		if err != nil {
			return "", err
		}
		return c.turn(id, "只回复 OK")
	})
	if err != nil {
		t.Fatal(err)
	}
	if answer != "OK" {
		t.Fatal("expected OK")
	}
}

func TestCodexLiveImage(t *testing.T) {
	if os.Getenv("EDICT_TEST_LIVE_IMAGE") != "once" {
		t.Skip("requires explicit consent for one live image request")
	}
	path := filepath.Join(t.TempDir(), "synthetic-red.png")
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	answer, err := withCodex(ctx, findCodex(), t.TempDir(), func(c codexClient) (string, error) {
		thread, err := c.thread()
		if err != nil {
			return "", err
		}
		return c.turn(thread, "请查看附图，只回答图像的主要颜色。", codexImage{Path: path})
	})
	if err != nil {
		t.Fatal(err)
	}
	lower := strings.ToLower(answer)
	if !strings.Contains(lower, "red") && !strings.Contains(answer, "红") {
		t.Fatalf("image request completed but color was not identified: %q", answer)
	}
}
