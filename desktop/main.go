package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"github.com/caanmert/ai-session-tool/internal/remote"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// ssh runs the app as its SSH_ASKPASS program to ask the window a
	// question; that run asks, prints the answer and exits.
	if remote.AskpassMain() {
		return
	}
	app := NewApp()
	if err := wails.Run(&options.App{
		Title: "ais — your coding workspace", Width: 1360, Height: 900,
		MinWidth: 960, MinHeight: 640,
		BackgroundColour: &options.RGBA{R: 250, G: 250, B: 249, A: 255}, // --canvas, light
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup, OnShutdown: app.shutdown, OnBeforeClose: app.beforeClose,
		Bind: []interface{}{app},
	}); err != nil {
		log.Fatal(err)
	}
}
