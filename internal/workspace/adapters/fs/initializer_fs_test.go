package fs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInitializerCreatesPandorxDirectoryIdempotently(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "project")
	initializer := NewInitializerFS()

	for range 2 {
		if err := initializer.Initialize(workspace); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(filepath.Join(workspace, ".pandorx"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatalf(".pandorx is not a directory: %s", info.Mode())
	}
}

func TestInitializerRejectsFileAsWorkspace(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(workspace, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := NewInitializerFS().Initialize(workspace); err == nil {
		t.Fatal("Initialize() error = nil, want error when workspace path is a file")
	}
	data, err := os.ReadFile(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("workspace file changed to %q", data)
	}
}
