package app

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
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
