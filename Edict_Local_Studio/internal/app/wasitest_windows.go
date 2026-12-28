package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

type testLog struct{ strings.Builder }

// Only compiler diagnostics and failed test cases may be sent for repair.
type testFailure struct{ diagnostic string }

func (e testFailure) Error() string { return e.diagnostic }

func (t *sourceTree) test(ctx context.Context, dataDir string) (string, error) {
	if t.nestedModule {
		return "", errors.New("未执行：检测到嵌套 Go 模块，请分别关联后再测试")
	}
	var note string
	if len(t.stack) > 0 {
		stack := strings.Join(slices.Sorted(maps.Keys(t.stack)), "、")
		if _, ok := t.files["go.mod"]; !ok {
			return "", fmt.Errorf("未执行：检测到 %s，请在项目环境手动测试并补录证据", stack)
		}
		note = "仅验证 Go，" + stack + " 仍需手动测试。\n"
	}
	result, err := runGoTests(ctx, dataDir, t.files)
	return note + result, err
}

func (l *testLog) Write(b []byte) (int, error) {
	if left := 16384 - l.Len(); left > 0 {
		l.Builder.Write(b[:min(left, len(b))])
	}
	return len(b), nil
}

// runGoTests builds only a local copy. No host filesystem, sockets or environment
// variables are exposed to the resulting WASI modules.
func runGoTests(ctx context.Context, dataDir string, files map[string]string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	mod := regexp.MustCompile(`(?m)^module[ \t]+([a-zA-Z0-9._/-]+)\s*$`).FindStringSubmatch(files["go.mod"])
	if len(mod) != 2 {
		return "", errors.New("未执行：请选择含 go.mod 的 Go 模块目录")
	}
	packages := map[string]bool{}
	for name := range files {
		if strings.HasSuffix(name, "_test.go") {
			packages[path.Dir(name)] = true
		}
	}
	if len(packages) == 0 {
		return "", errors.New("未执行：未找到 Go 测试文件")
	}
	tool, err := exec.LookPath("go.exe")
	if err != nil || !filepath.IsAbs(tool) {
		return "", errors.New("未执行：本机缺少 Go 工具链")
	}
	tmp, err := os.MkdirTemp(dataDir, "wasi-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	src := filepath.Join(tmp, "src")
	if err = os.Mkdir(src, 0700); err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(src, "go.mod"), []byte("module "+mod[1]+"\n\ngo 1.22\n"), 0600); err != nil {
		return "", err
	}
	for name, body := range files {
		if !strings.HasSuffix(name, ".go") || !sourceName(name) {
			continue
		}
		target := filepath.Join(src, name)
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return "", err
		}
		if err = os.WriteFile(target, []byte(body), 0600); err != nil {
			return "", err
		}
	}
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithCloseOnContextDone(true).WithMemoryLimitPages(4096))
	defer rt.Close(context.Background())
	if _, err = wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return "", err
	}
	var summary strings.Builder
	dirs := []string{}
	for dir := range packages {
		dirs = append(dirs, dir)
	}
	slices.Sort(dirs)
	for i, dir := range dirs {
		binary := filepath.Join(tmp, fmt.Sprintf("test%d.wasm", i))
		cmd := exec.CommandContext(ctx, tool, "test", "-c", "-vet=off", "-o", binary, ".")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Dir = filepath.Join(src, dir)
		cmd.Env = []string{"SYSTEMROOT=" + os.Getenv("SYSTEMROOT"), "PATH=" + filepath.Dir(tool), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0", "GOENV=off", "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off", "GOTELEMETRY=off", "GOPATH=" + filepath.Join(tmp, "gp"), "GOCACHE=" + filepath.Join(tmp, "cache"), "TEMP=" + tmp, "TMP=" + tmp, "USERPROFILE=" + tmp}
		var log testLog
		cmd.Stdout = &log
		cmd.Stderr = &log
		if err = cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return summary.String(), ctx.Err()
			}
			if log.Len() == 0 {
				return summary.String(), fmt.Errorf("%s 离线编译失败：%w", dir, err)
			}
			diagnostic := strings.ReplaceAll(log.String(), tmp, "<临时目录>")
			if strings.Contains(diagnostic, "no required module provides package") || strings.Contains(diagnostic, "build constraints exclude all Go files") || strings.Contains(diagnostic, "is not in std") {
				return summary.String(), fmt.Errorf("%s 离线依赖或平台不支持，请手动验证\n%s", dir, diagnostic)
			}
			return summary.String(), testFailure{fmt.Sprintf("%s 离线编译失败\n%s", dir, diagnostic)}
		}
		wasm, err := os.ReadFile(binary)
		if err != nil {
			return summary.String(), fmt.Errorf("%s 无可用的 WASI 测试程序：%w", dir, err)
		}
		log.Reset()
		cfg := wazero.NewModuleConfig().WithName("").WithArgs("test", "-test.v").WithRandSource(rand.Reader).WithSysNanotime().WithSysWalltime().WithSysNanosleep().WithStdout(&log).WithStderr(&log)
		_, err = rt.InstantiateWithConfig(ctx, wasm, cfg)
		if err != nil {
			if ctx.Err() != nil {
				return summary.String(), ctx.Err()
			}
			if strings.Contains(log.String(), "--- FAIL: ") {
				return summary.String(), testFailure{fmt.Sprintf("%s 测试失败\n%s", dir, log.String())}
			}
			return summary.String(), fmt.Errorf("%s 测试失败：%w\n%s", dir, err, log.String())
		}
		if !strings.Contains(log.String(), "--- PASS: ") {
			return summary.String(), fmt.Errorf("%s 未观察到通过的测试用例", dir)
		}
		fmt.Fprintf(&summary, "%s · %d 项通过\n", dir, strings.Count(log.String(), "--- PASS: "))
	}
	return summary.String(), nil
}
