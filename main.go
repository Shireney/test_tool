package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	application.RegisterEvent[string]("ai:delta")
	application.RegisterEvent[string]("ai:done")
	application.RegisterEvent[TestResult]("test:result")
	application.RegisterEvent[string]("test:token")
	application.RegisterEvent[string]("update:log")
	application.RegisterEvent[string]("update:progress")

	app := application.New(application.Options{
		Name:        "TestTool",
		Description: "扫描接口、生成文档，并用本地或云端模型生成和执行测试",
		Services: []application.Service{
			application.NewService(&AppService{}),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	if err := setupUpdater(app); err != nil {
		log.Printf("更新中心: %v", err)
	}

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "TestTool",
		Width:            1440,
		Height:           900,
		MinWidth:         960,
		MinHeight:        640,
		Frameless:        true,
		BackgroundColour: application.NewRGB(14, 18, 24),
		URL:              "/",
		Windows: application.WindowsWindow{
			Theme:                             application.Dark,
			DisableFramelessWindowDecorations: true,
		},
		Mac: application.MacWindow{
			Backdrop: application.MacBackdropTranslucent,
			TitleBar: application.MacTitleBarHiddenInset,
		},
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
