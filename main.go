package main

import (
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func main() {
	app := application.New(application.Options{
		Name:        "Harness",
		Description: "A htmx-driven desktop demo on Wails v3",
		Assets: application.AssetOptions{
			Handler: newHandler(),
		},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:  "Harness",
		Width:  800,
		Height: 600,
		URL:    "/",
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
