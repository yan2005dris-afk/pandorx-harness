package main

import (
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// studioMenu builds Studio's native desktop menu from Wails menu roles.
// Roles provide the platform's standard items and shortcuts (Ctrl/Cmd+Q,
// R, Z/Y, X/C/V, A, +/-/0), so no accelerators need to be declared here
// except the one of "Abrir carpeta…".
// It must run after application.New because some roles resolve against
// the global application.
func studioMenu(app *application.App, workspace *WorkspaceService) *application.Menu {
	menu := application.NewMenu()

	// AppMenu is the macOS application menu; other platforms ignore it.
	menu.AddRole(application.AppMenu)

	file := menu.AddSubmenu("File")
	file.Add("Abrir carpeta…").
		SetAccelerator("CmdOrCtrl+O").
		OnClick(func(*application.Context) {
			// The dialog and the broker start can take seconds: never block the UI thread.
			go openWorkspaceFromMenu(app, workspace)
		})
	file.AddSeparator()
	if runtime.GOOS == "darwin" {
		file.AddRole(application.CloseWindow)
	} else {
		file.AddRole(application.Quit)
	}

	menu.AddRole(application.EditMenu)
	menu.AddRole(application.ViewMenu)
	menu.AddRole(application.WindowMenu)

	help := menu.AddSubmenu("Help")
	help.Add("Acerca de Studio").OnClick(func(*application.Context) {
		app.Menu.ShowAbout()
	})

	return menu
}

// openWorkspaceFromMenu runs the same flow as the Studio panel and tells the
// frontend the resolved paths, or the error.
func openWorkspaceFromMenu(app *application.App, workspace *WorkspaceService) {
	paths, err := workspace.Open()
	if err != nil {
		app.Event.Emit("workspace:error", err.Error())
		return
	}
	if paths.Workspace == "" {
		return // the dialog was cancelled
	}
	app.Event.Emit("workspace:opened", paths)
}
