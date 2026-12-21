package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wcz0/gradedesk/internal/version"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()
	defer app.crash.CapturePanic("main")
	err := wails.Run(&options.App{
		Title:     version.AppTitle,
		Width:     1180,
		Height:    760,
		MinWidth:  880,
		MinHeight: 580,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "github.com/wcz0/gradedesk",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.focusMainWindow()
			},
		},
		Bind: []any{
			app,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
