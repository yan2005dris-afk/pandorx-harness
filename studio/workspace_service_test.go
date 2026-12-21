package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadsWithoutWorkspaceFailCleanly(t *testing.T) {
	service := NewWorkspaceService()

	if _, err := service.Tasks(""); !errors.Is(err, errNoWorkspace) {
		t.Errorf("Tasks error = %v, want %v", err, errNoWorkspace)
	}
	if _, err := service.Task("example"); !errors.Is(err, errNoWorkspace) {
		t.Errorf("Task error = %v, want %v", err, errNoWorkspace)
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
