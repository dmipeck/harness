package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
)

func runApp(cfg appConfig) error {
	app := application.New(application.Options{
		Name:        "Harness",
		Description: "A htmx-driven desktop demo on Wails v3",
		Assets: application.AssetOptions{
			Handler: newHandler(),
		},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  cfg.Title,
		Width:  cfg.Width,
		Height: cfg.Height,
		URL:    "/",
	})
	return app.Run()
}
