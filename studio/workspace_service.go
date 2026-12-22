package main

import (
	"context"
	"errors"
	"os"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	ipc "github.com/yan2005dris-afk/pandorx/pkg/ipc"
	"github.com/yan2005dris-afk/pandorx/pkg/project"
)

// WorkspacePaths is the resolved selection for one workspace directory.
// Initialized reports whether the project database already exists: without it
// there is nothing to read and no broker is started.
type WorkspacePaths struct {
	Workspace   string `json:"workspace"`
	DBPath      string `json:"dbPath"`
	SocketPath  string `json:"socketPath"`
	Broker      string `json:"broker"`
	Initialized bool   `json:"initialized"`
}

// WorkspaceService opens a directory picker, resolves the shared project paths
// and ensures the local broker. It never opens the workspace database: the
// Studio reads go over IPC through the broker socket.
type WorkspaceService struct {
	broker *brokerRuntime

	mu     sync.Mutex
	client *ipc.StudioClient
}

// NewWorkspaceService returns the service bound by main.
func NewWorkspaceService() *WorkspaceService { return &WorkspaceService{broker: &brokerRuntime{}} }

// Open asks for a project directory and returns its resolved paths. A
// cancelled dialog returns the zero value. On success it reconnects the Studio
// IPC client to the broker of the opened workspace.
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
	// A folder without an initialized project only reports its paths: starting
	// a broker there would serve an empty database.
	if !fileExists(paths.DBPath) {
		return paths, nil
	}
	paths.Initialized = true
	state, err := s.broker.Ensure(paths.SocketPath, paths.Workspace, paths.DBPath)
	if err != nil {
		return WorkspacePaths{}, err
	}
	client, err := ipc.DialStudio(context.Background(), paths.SocketPath)
	if err != nil {
		return WorkspacePaths{}, err
	}
	s.mu.Lock()
	previous := s.client
	s.client = client
	s.mu.Unlock()
	if previous != nil {
		_ = previous.Close()
	}
	paths.Broker = state
	return paths, nil
}

// errNoWorkspace is the error of a read before any project is opened.
var errNoWorkspace = errors.New("workspace: no project is open")

// studio returns the IPC client of the opened workspace or a clear error.
func (s *WorkspaceService) studio() (*ipc.StudioClient, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == nil {
		return nil, errNoWorkspace
	}
	return s.client, nil
}

// Tasks lists the tasks of the opened workspace, optionally by status.
func (s *WorkspaceService) Tasks(status string) (ipc.TaskList, error) {
	client, err := s.studio()
	if err != nil {
		return ipc.TaskList{}, err
	}
	return client.Tasks(context.Background(), status)
}

// Task reads one task by slug with its plan and subtasks.
func (s *WorkspaceService) Task(slug string) (ipc.TaskDetail, error) {
	client, err := s.studio()
	if err != nil {
		return ipc.TaskDetail{}, err
	}
	return client.Task(context.Background(), slug)
}

// Conversation reads one conversation with its newest messages.
func (s *WorkspaceService) Conversation(id string) (ipc.Conversation, error) {
	client, err := s.studio()
	if err != nil {
		return ipc.Conversation{}, err
	}
	return client.ReadConversation(context.Background(), id)
}

// Conversations lists the stored conversations of the opened workspace.
func (s *WorkspaceService) Conversations() (ipc.ConversationList, error) {
	client, err := s.studio()
	if err != nil {
		return ipc.ConversationList{}, err
	}
	return client.Conversations(context.Background())
}

// ChatSend runs one chat turn over the opened workspace and forwards its
// streamed fragments to the frontend as "chat:delta" events. The broker owns
// the turn: Studio only relays the deltas and returns the final answer.
func (s *WorkspaceService) ChatSend(request ipc.ChatSendRequest) (ipc.ChatSendResult, error) {
	client, err := s.studio()
	if err != nil {
		return ipc.ChatSendResult{}, err
	}
	return client.ChatSend(context.Background(), request, func(delta string) {
		if app := application.Get(); app != nil {
			app.Event.Emit("chat:delta", map[string]string{
				"conversation_id": request.ConversationID,
				"delta":           delta,
			})
		}
	})
}

// ChatCancel stops the chat turn running on the opened workspace. The broker
// cancels the active turn when no request id is given; the streaming ChatSend
// reports the outcome.
func (s *WorkspaceService) ChatCancel() error {
	client, err := s.studio()
	if err != nil {
		return err
	}
	return client.ChatCancel(context.Background(), "")
}

// Close ends the IPC client and the broker started here.
func (s *WorkspaceService) Close() {
	s.mu.Lock()
	client := s.client
	s.client = nil
	s.mu.Unlock()
	if client != nil {
		_ = client.Close()
	}
	s.broker.Stop()
}

// fileExists reports whether path is an existing regular file.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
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
