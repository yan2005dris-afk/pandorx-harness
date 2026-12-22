package main

import (
	"errors"
	"os"
	"path/filepath"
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
