package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunInitializesWorkspace(t *testing.T) {
	dir := t.TempDir()

	result, err := NewService().Run(Request{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if result.Path != dir {
		t.Fatalf("result path = %q, want %q", result.Path, dir)
	}
	info, err := os.Stat(filepath.Join(dir, ".pandorx"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatalf(".pandorx is not a directory: %s", info.Mode())
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Fatalf(".pandorx mode = %o, want 700", mode)
	}
}

func TestRunIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	service := NewService()

	for range 2 {
		if _, err := service.Run(Request{Dir: dir}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRunRequiresDirectory(t *testing.T) {
	if _, err := NewService().Run(Request{}); err == nil {
		t.Fatal("Run() error = nil, want directory validation error")
	}
}

func TestRunRejectsFileAsWorkspace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(dir, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := NewService().Run(Request{Dir: dir})
	if err == nil {
		t.Fatal("Run() error = nil, want error when workspace path is a file")
	}
	if !strings.Contains(err.Error(), "workspace: initialize") {
		t.Fatalf("Run() error = %v, want wrapped initialize error", err)
	}
	data, readErr := os.ReadFile(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != "keep" {
		t.Fatalf("workspace file changed to %q", data)
	}
}
