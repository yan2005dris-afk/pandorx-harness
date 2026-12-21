package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureRuntimeDirIsPrivate(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "run", "broker.sock")
	dir, err := EnsureRuntimeDir(socket)
	if err != nil {
		t.Fatalf("EnsureRuntimeDir: %v", err)
	}
	if want := filepath.Dir(socket); dir != want {
		t.Errorf("dir = %q, want %q", dir, want)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf("mode = %04o, want 0700", info.Mode().Perm())
	}
}

func TestEnsureRuntimeDirRejectsPublicDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permissions")
	}
	dir := filepath.Join(t.TempDir(), "run")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureRuntimeDir(filepath.Join(dir, "broker.sock")); err == nil {
		t.Fatal("EnsureRuntimeDir accepted a 0755 directory")
	}
}

func TestEnsureRuntimeDirRejectsEmptySocket(t *testing.T) {
	if _, err := EnsureRuntimeDir(""); err == nil {
		t.Fatal("EnsureRuntimeDir(\"\") succeeded, want an error")
	}
}
