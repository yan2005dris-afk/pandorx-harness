package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveUsesStorageRoot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PANDORX_HOME", root)
	t.Setenv("PANDORX_DB", "")

	workspace := t.TempDir()
	paths, err := Resolve(workspace)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if !filepath.IsAbs(paths.Workspace) {
		t.Errorf("Workspace = %q, want an absolute path", paths.Workspace)
	}
	if want := filepath.Join(root, "projects"); !strings.HasPrefix(paths.DBPath, want) {
		t.Errorf("DBPath = %q, want it under %q", paths.DBPath, want)
	}
	if want := filepath.Join(filepath.Dir(paths.DBPath), "run", "broker.sock"); paths.SocketPath != want {
		t.Errorf("SocketPath = %q, want %q", paths.SocketPath, want)
	}
	if paths.RuntimeDir() != filepath.Join(filepath.Dir(paths.DBPath), "run") {
		t.Errorf("RuntimeDir = %q, want the socket parent", paths.RuntimeDir())
	}
}

func TestResolveHonoursPANDORXDBOverride(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "custom.db")
	t.Setenv("PANDORX_DB", dbPath)

	paths, err := Resolve(t.TempDir())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if paths.DBPath != dbPath {
		t.Errorf("DBPath = %q, want %q", paths.DBPath, dbPath)
	}
	if want := filepath.Join(filepath.Dir(dbPath), "run", "broker.sock"); paths.SocketPath != want {
		t.Errorf("SocketPath = %q, want %q", paths.SocketPath, want)
	}
}

func TestResolveSharesDeclaredProjectName(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PANDORX_HOME", root)
	t.Setenv("PANDORX_DB", "")

	workspace := t.TempDir()
	configDir := filepath.Join(workspace, ".pandorx")
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "config.json"), []byte(`{"project_name":"Mi Proyecto"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	paths, err := Resolve(workspace)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if want := filepath.Join(root, "projects", "mi-proyecto", "pandorx.db"); paths.DBPath != want {
		t.Errorf("DBPath = %q, want %q", paths.DBPath, want)
	}
}

func TestResolveRejectsEmptyWorkspace(t *testing.T) {
	if _, err := Resolve(""); err == nil {
		t.Fatal("Resolve(\"\") succeeded, want an error")
	}
}
