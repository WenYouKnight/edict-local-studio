package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/WenYouKnight/edict-local-studio/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	dataDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	dataDir = filepath.Join(dataDir, "Edict Local Studio")
	service, err := app.NewService(dataDir)
	if err != nil {
		log.Fatal(err)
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
		Description: "本地 AI 研发工作台",
		Services:    []application.Service{application.NewService(service)},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})
	appHost.Window.NewWithOptions(window)
	if err := appHost.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "application exited: %v\n", err)
		os.Exit(1)
	}
}
