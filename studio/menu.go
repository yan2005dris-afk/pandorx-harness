package main

import "github.com/wailsapp/wails/v3/pkg/application"

// studioMenu builds Studio's native desktop menu from Wails menu roles.
// Roles provide the platform's standard items and shortcuts (Ctrl/Cmd+Q,
// R, Z/Y, X/C/V, A, +/-/0), so no accelerators need to be declared here.
// It must run after application.New because some roles resolve against
// the global application.
func studioMenu(app *application.App) *application.Menu {
	menu := application.NewMenu()

	// AppMenu is the macOS application menu; other platforms ignore it.
	menu.AddRole(application.AppMenu)
	menu.AddRole(application.FileMenu)
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.ViewMenu)
	menu.AddRole(application.WindowMenu)

	help := menu.AddSubmenu("Help")
	help.Add("Acerca de Studio").OnClick(func(*application.Context) {
		app.Menu.ShowAbout()
	})

	return menu
}
