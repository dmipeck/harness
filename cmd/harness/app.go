package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
)

func runApp(cfg appConfig) error {
	chat := newChatService(newOpenAIStream(cfg.ModelBaseURL, cfg.Model, cfg.APIKey), func(name string, data any) {
		application.Get().Event.Emit(name, data)
	})
	chat.commandTimeout = cfg.CommandTimeout
	chat.skillsMaxDepth = cfg.SkillsMaxDepth
	sessionRoot, err := defaultSessionsRoot()
	if err != nil {
		return err
	}
	chat.useSessionStore(sessionRoot, cfg.Workspace)
	app := application.New(application.Options{
		Name:        "Harness",
		Description: "A Wails chat window",
		Services: []application.Service{
			application.NewService(chat),
		},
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
