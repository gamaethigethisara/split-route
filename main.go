package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()

	state := options.Normal
	for _, arg := range os.Args[1:] {
		if arg == "--minimized" && app.store != nil && app.store.Snapshot().Settings.StartMinimized {
			state = options.Minimised
		}
	}

	err := wails.Run(&options.App{
		Title:            "Split Route",
		Width:            1120,
		Height:           740,
		MinWidth:         920,
		MinHeight:        600,
		WindowStartState: state,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 14, G: 17, B: 27, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "split-route-6c8cff2fc8b0",
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				if app.ctx != nil {
					runtime.WindowUnminimise(app.ctx)
					runtime.WindowShow(app.ctx)
				}
			},
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
