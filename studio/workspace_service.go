package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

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

	mu        sync.Mutex
	client    *ipc.StudioClient
	workspace string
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
	// The workspace directory is kept for the local commands of the chat, also
	// when the project is not initialized yet and no broker starts.
	s.mu.Lock()
	s.workspace = paths.Workspace
	s.mu.Unlock()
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

// Workspace returns the opened workspace directory, or "" when none is open.
func (s *WorkspaceService) Workspace() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.workspace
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

// CreateTask creates or updates one task of the opened workspace board.
func (s *WorkspaceService) CreateTask(request ipc.TaskMutationRequest) (ipc.TaskDetail, error) {
	client, err := s.studio()
	if err != nil {
		return ipc.TaskDetail{}, err
	}
	return client.CreateTask(context.Background(), request)
}

// MoveTask moves one task to another column of the opened workspace board.
func (s *WorkspaceService) MoveTask(request ipc.TaskMutationRequest) (ipc.TaskDetail, error) {
	client, err := s.studio()
	if err != nil {
		return ipc.TaskDetail{}, err
	}
	return client.MoveTask(context.Background(), request)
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

// ShellResult is the bounded outcome of one local command: the combined
// output, its exit code and how long it took.
type ShellResult struct {
	ExitCode   int    `json:"exitCode"`
	Output     string `json:"output"`
	Truncated  bool   `json:"truncated"`
	DurationMs int64  `json:"durationMs"`
}

const (
	// shellCommandLimit bounds one command line (4 KiB).
	shellCommandLimit = 4 << 10
	// shellOutputLimit bounds the combined output kept from one command (64 KiB).
	shellOutputLimit = 64 << 10
	// shellTimeout bounds one command run (60 s).
	shellTimeout = 60 * time.Second
)

// RunShell runs one command in the directory of the opened workspace and
// returns its bounded combined output. A non-zero exit code is a result, not
// an error; only a command that cannot start or finish (timeout) reports one.
func (s *WorkspaceService) RunShell(command string) (ShellResult, error) {
	s.mu.Lock()
	dir := s.workspace
	s.mu.Unlock()
	if dir == "" {
		return ShellResult{}, errNoWorkspace
	}
	if strings.TrimSpace(command) == "" {
		return ShellResult{}, errors.New("shell: empty command")
	}
	if len(command) > shellCommandLimit {
		return ShellResult{}, fmt.Errorf("shell: command exceeds %d bytes", shellCommandLimit)
	}
	ctx, cancel := context.WithTimeout(context.Background(), shellTimeout)
	defer cancel()
	name, args := "sh", []string{"-lc", command}
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/C", command}
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	// The workspace tools resolve from the user's environment (PATH, HOME…);
	// only the working directory changes.
	cmd.Env = os.Environ()
	output := &limitedBuffer{limit: shellOutputLimit}
	// One shared writer keeps stdout and stderr interleaved in arrival order.
	cmd.Stdout = output
	cmd.Stderr = output
	started := time.Now()
	err := cmd.Run()
	result := ShellResult{
		Output:     output.String(),
		Truncated:  output.Truncated(),
		DurationMs: time.Since(started).Milliseconds(),
	}
	if ctx.Err() == context.DeadlineExceeded {
		return result, fmt.Errorf("shell: command timed out after %s", shellTimeout)
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			result.ExitCode = exit.ExitCode()
			return result, nil
		}
		return result, err
	}
	return result, nil
}

// limitedBuffer keeps the first limit bytes written to it and drains the rest,
// so a command never blocks on a full pipe after the cap is reached.
type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.limit - b.buf.Len(); room > 0 {
		if len(p) <= room {
			b.buf.Write(p)
		} else {
			b.buf.Write(p[:room])
			b.truncated = true
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *limitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

// Close ends the IPC client and the broker started here.
func (s *WorkspaceService) Close() {
	s.mu.Lock()
	client := s.client
	s.client = nil
	s.workspace = ""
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
