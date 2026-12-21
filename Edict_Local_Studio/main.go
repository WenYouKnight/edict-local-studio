package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/WenYouKnight/edict-local-studio/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed frontend/src/edict.png
var appIcon []byte

func main() {
	if err := run(); err != nil {
		text, _ := windows.UTF16PtrFromString("无法打开安装目录中的应用数据。请确认安装在 C 盘以外且有写入权限。\n\n" + err.Error())
		windows.MessageBox(0, text, windows.StringToUTF16Ptr("Edict Local Studio"), windows.MB_OK|windows.MB_ICONERROR)
		log.Fatal(err)
	}
}

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	dataDir, err := app.InstallDataDir(filepath.Dir(exe))
	if err != nil {
		return err
	}
	legacy := ""
	if old, err := os.UserConfigDir(); err == nil {
		legacy = filepath.Join(old, "Edict Local Studio")
	}
	if err := app.PrepareStorage(dataDir, legacy); err != nil {
		return err
	}
	for key, dir := range map[string]string{"TEMP": "temp", "TMP": "temp", "WEBVIEW2_USER_DATA_FOLDER": "webview"} {
		if err := os.Setenv(key, filepath.Join(dataDir, dir)); err != nil {
			return err
		}
	}
	service, err := app.NewService(dataDir)
	if err != nil {
		return err
	}
	defer service.Close()

	window := application.WebviewWindowOptions{
		Title:     "Edict Local Studio",
		Width:     1400,
		Height:    900,
		MinWidth:  1080,
		MinHeight: 720,
	}

	appHost := application.New(application.Options{
		Name:        "Edict Local Studio",
		Icon:        appIcon,
		Description: "本地 AI 研发工作台",
		Services:    []application.Service{application.NewService(service)},
		Windows:     application.WindowsOptions{WebviewUserDataPath: filepath.Join(dataDir, "webview")},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})
	appHost.Window.NewWithOptions(window)
	if err := appHost.Run(); err != nil {
		return fmt.Errorf("application exited: %w", err)
	}
	return nil
}
