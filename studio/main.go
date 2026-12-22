package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	workspace := NewWorkspaceService()
	app := application.New(application.Options{
		Name:        "pandorx-studio-poc",
		Description: "Experimental desktop shell for Studio",
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Services: []application.Service{
			application.NewService(NewSessionService()),
			application.NewService(workspace),
			application.NewService(NewProviderService(workspace)),
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "Studio — Wails PoC",
		Width:     960,
		Height:    600,
		MinWidth:  480,
		MinHeight: 320,
		URL:       "/",
		// En Windows/Linux la ventana hereda el menú de la aplicación.
		UseApplicationMenu: true,
	})

	app.Menu.Set(studioMenu(app, workspace))

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
