package main

import (
	"context"
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:ui/*
var embedAssets embed.FS

func main() {
	app, err := NewApp()
	if err != nil {
		log.Fatal(err)
	}

	err = wails.Run(&options.App{
		Title:  "Leovpn — Unleash Secure Freedom.",
		Width:  900,
		Height: 700,
		AssetServer: &assetserver.Options{
			Assets: embedAssets,
		},
		OnStartup:  app.onStartup,
		OnShutdown: app.onShutdown,
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}

func (a *App) onStartup(ctx context.Context) {
	a.ctx = ctx
}

func (a *App) onShutdown(_ context.Context) {
	a.vm.Disconnect()
	a.log.StopFileLogging()
}
