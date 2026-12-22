package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	ipc "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

func TestFileExists(t *testing.T) {
	dir := t.TempDir()
	if fileExists(dir) {
		t.Error("a directory must not count as an initialized project")
	}
	if fileExists(filepath.Join(dir, "missing.db")) {
		t.Error("a missing file reported as existing")
	}
	path := filepath.Join(dir, "pandorx.db")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !fileExists(path) {
		t.Error("an existing project database was not detected")
	}
}

func TestReadsWithoutWorkspaceFailCleanly(t *testing.T) {
	service := NewWorkspaceService()

	if _, err := service.Tasks(""); !errors.Is(err, errNoWorkspace) {
		t.Errorf("Tasks error = %v, want %v", err, errNoWorkspace)
	}
	if _, err := service.Task("example"); !errors.Is(err, errNoWorkspace) {
		t.Errorf("Task error = %v, want %v", err, errNoWorkspace)
	}
	if _, err := service.CreateTask(ipc.TaskMutationRequest{Slug: "example", Title: "Ejemplo"}); !errors.Is(err, errNoWorkspace) {
		t.Errorf("CreateTask error = %v, want %v", err, errNoWorkspace)
	}
	if _, err := service.MoveTask(ipc.TaskMutationRequest{Slug: "example", Status: "review"}); !errors.Is(err, errNoWorkspace) {
		t.Errorf("MoveTask error = %v, want %v", err, errNoWorkspace)
	}
	if _, err := service.Conversation("cs_example"); !errors.Is(err, errNoWorkspace) {
		t.Errorf("Conversation error = %v, want %v", err, errNoWorkspace)
	}
	if _, err := service.Conversations(); !errors.Is(err, errNoWorkspace) {
		t.Errorf("Conversations error = %v, want %v", err, errNoWorkspace)
	}
	if _, err := service.ChatSend(ipc.ChatSendRequest{Message: "hola"}); !errors.Is(err, errNoWorkspace) {
		t.Errorf("ChatSend error = %v, want %v", err, errNoWorkspace)
	}
	if err := service.ChatCancel(); !errors.Is(err, errNoWorkspace) {
		t.Errorf("ChatCancel error = %v, want %v", err, errNoWorkspace)
	}
}

func TestRunShellWithoutWorkspaceFailsCleanly(t *testing.T) {
	service := NewWorkspaceService()

	if _, err := service.RunShell("echo hola"); !errors.Is(err, errNoWorkspace) {
		t.Errorf("RunShell error = %v, want %v", err, errNoWorkspace)
	}
}

func TestRunShellRejectsInvalidCommands(t *testing.T) {
	service := NewWorkspaceService()
	service.workspace = t.TempDir()

	for _, command := range []string{"", "   ", strings.Repeat("a", shellCommandLimit+1)} {
		if _, err := service.RunShell(command); err == nil {
			t.Errorf("RunShell(%q) accepted an invalid command", command)
		}
	}
}

// The shell tests run real sh commands: skip them where sh does not exist.
func requireShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the tests use sh commands")
	}
}

func TestRunShellRunsInTheWorkspace(t *testing.T) {
	requireShell(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "marker.txt"), []byte("workspace"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := NewWorkspaceService()
	service.workspace = dir

	result, err := service.RunShell("cat marker.txt")
	if err != nil {
		t.Fatalf("RunShell: %v", err)
	}
	if result.ExitCode != 0 {
		t.Errorf("ExitCode = %d, want 0", result.ExitCode)
	}
	if result.Output != "workspace" {
		t.Errorf("Output = %q, want %q", result.Output, "workspace")
	}
	if result.Truncated {
		t.Error("a short output was reported as truncated")
	}
	if result.DurationMs < 0 {
		t.Errorf("DurationMs = %d, want >= 0", result.DurationMs)
	}
}

func TestRunShellReturnsNonZeroExitAsResult(t *testing.T) {
	requireShell(t)
	service := NewWorkspaceService()
	service.workspace = t.TempDir()

	result, err := service.RunShell("printf out; printf err >&2; exit 3")
	if err != nil {
		t.Fatalf("a non-zero exit must not be a Go error: %v", err)
	}
	if result.ExitCode != 3 {
		t.Errorf("ExitCode = %d, want 3", result.ExitCode)
	}
	if !strings.Contains(result.Output, "out") || !strings.Contains(result.Output, "err") {
		t.Errorf("Output = %q, want stdout and stderr combined", result.Output)
	}
}

func TestRunShellTruncatesLargeOutput(t *testing.T) {
	requireShell(t)
	service := NewWorkspaceService()
	service.workspace = t.TempDir()

	result, err := service.RunShell("head -c 70000 /dev/zero | tr '\\0' x")
	if err != nil {
		t.Fatalf("RunShell: %v", err)
	}
	if len(result.Output) != shellOutputLimit {
		t.Errorf("len(Output) = %d, want %d", len(result.Output), shellOutputLimit)
	}
	if !result.Truncated {
		t.Error("an output over the cap was not marked as truncated")
	}
}

func TestLimitedBufferKeepsTheFirstBytesAndDrains(t *testing.T) {
	buffer := &limitedBuffer{limit: 4}
	for _, chunk := range []string{"abc", "def"} {
		if n, err := buffer.Write([]byte(chunk)); err != nil || n != len(chunk) {
			t.Errorf("Write(%q) = %d, %v; want %d, nil", chunk, n, err, len(chunk))
		}
	}
	if got := buffer.String(); got != "abcd" {
		t.Errorf("String() = %q, want %q", got, "abcd")
	}
	if !buffer.Truncated() {
		t.Error("the overflow was not marked as truncated")
	}
	// An output exactly at the cap is complete; only a later write truncates.
	full := &limitedBuffer{limit: 2}
	_, _ = full.Write([]byte("ab"))
	if full.Truncated() {
		t.Error("an output exactly at the cap was marked as truncated")
	}
	_, _ = full.Write([]byte("c"))
	if !full.Truncated() {
		t.Error("a write after the cap was not marked as truncated")
	}
}

func TestResolveWorkspaceCancelled(t *testing.T) {
	paths, err := resolveWorkspace("")
	if err != nil {
		t.Fatalf("resolveWorkspace: %v", err)
	}
	if paths != (WorkspacePaths{}) {
		t.Errorf("paths = %+v, want the zero value", paths)
	}
}

func TestResolveWorkspaceReturnsSharedPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	t.Setenv("PANDORX_DB", "")

	dir := t.TempDir()
	paths, err := resolveWorkspace(dir)
	if err != nil {
		t.Fatalf("resolveWorkspace: %v", err)
	}
	if paths.Workspace != dir {
		t.Errorf("Workspace = %q, want %q", paths.Workspace, dir)
	}
	if want := filepath.Join(home, "projects"); !strings.HasPrefix(paths.DBPath, want) {
		t.Errorf("DBPath = %q, want it under %q", paths.DBPath, want)
	}
	if want := filepath.Join(filepath.Dir(paths.DBPath), "run", "broker.sock"); paths.SocketPath != want {
		t.Errorf("SocketPath = %q, want %q", paths.SocketPath, want)
	}
}
