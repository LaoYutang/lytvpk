package main

import (
	"context"
	"embed"
	"os"

	backend "vpk-manager/internal/app"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

// AppVersion 版本号，会在编译时通过 -ldflags 注入
var AppVersion = "0.0.0"

func main() {
	backend.AppVersion = AppVersion

	// 确保单例运行
	// 如果已有实例运行，会将参数传递给已有实例并退出
	backend.EnsureSingleton(os.Args)

	// Create an instance of the app structure
	app := backend.NewApp()

	// 恢复上次退出时的窗口尺寸
	windowState := backend.InitialWindowState(app)
	startState := options.Normal
	if windowState.Maximised {
		startState = options.Maximised
	}

	// Create application with options
	err := wails.Run(&options.App{
		Title:            "LytVPK 求生工具箱",
		Width:            windowState.Width,
		Height:           windowState.Height,
		MinWidth:         backend.MinWindowWidth,
		MinHeight:        backend.MinWindowHeight,
		WindowStartState: startState,
		Frameless:        true,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 27, G: 38, B: 54, A: 1},
		OnStartup:        app.Startup,
		OnBeforeClose:    app.BeforeClose,
		OnShutdown:       func(ctx context.Context) { backend.Shutdown(app, ctx) },
		Bind: []any{
			app,
		},
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop: true,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
