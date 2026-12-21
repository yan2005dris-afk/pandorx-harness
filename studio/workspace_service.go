package main

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/yan2005dris-afk/pandorx/pkg/project"
)

// WorkspacePaths is the resolved selection for one workspace directory.
type WorkspacePaths struct {
	Workspace  string `json:"workspace"`
	DBPath     string `json:"dbPath"`
	SocketPath string `json:"socketPath"`
	Broker     string `json:"broker"`
}

// WorkspaceService opens a directory picker, resolves the shared project paths
// and ensures the local broker. It never opens the workspace database.
type WorkspaceService struct {
	broker *brokerRuntime
}

// NewWorkspaceService returns the service bound by main.
func NewWorkspaceService() *WorkspaceService { return &WorkspaceService{broker: &brokerRuntime{}} }

// Open asks for a project directory and returns its resolved paths. A
// cancelled dialog returns the zero value.
func (s *WorkspaceService) Open() (WorkspacePaths, error) {
	app := application.Get()
	if app == nil {
		return WorkspacePaths{}, errors.New("workspace: no Wails application")
	}
	dir, err := app.Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle("Abrir carpeta de proyecto").
		PromptForSingleSelection()
	if err != nil {
		return WorkspacePaths{}, err
	}
	paths, err := resolveWorkspace(dir)
	if err != nil || paths.Workspace == "" {
		return paths, err
	}
	state, err := s.broker.Ensure(paths.SocketPath, paths.Workspace, paths.DBPath)
	if err != nil {
		return WorkspacePaths{}, err
	}
	paths.Broker = state
	return paths, nil
}

// resolveWorkspace resolves one directory; "" means the dialog was cancelled.
func resolveWorkspace(dir string) (WorkspacePaths, error) {
	if dir == "" {
		return WorkspacePaths{}, nil
	}
	paths, err := project.Resolve(dir)
	if err != nil {
		return WorkspacePaths{}, err
	}
	return WorkspacePaths{Workspace: paths.Workspace, DBPath: paths.DBPath, SocketPath: paths.SocketPath}, nil
}
