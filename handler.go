package main

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed frontend
var frontendFS embed.FS

// newHandler serves the embedded frontend and answers the Greeting endpoint.
// The whole app UI goes through this handler instead of Wails' generated
// bindings, so htmx can drive it with plain HTTP requests.
func newHandler() http.Handler {
	assets, err := fs.Sub(frontendFS, "frontend")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /greeting", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<p>hello world</p>"))
	})
	mux.Handle("GET /", http.FileServerFS(assets))
	return mux
}
