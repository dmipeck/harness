package main

import (
	"embed"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var frontendFS embed.FS

func newHandler() http.Handler {
	return application.AssetFileServerFS(frontendFS)
}
