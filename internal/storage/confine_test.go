package storage

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func writeConfinedFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLocalPathRejectsPathsThatEscape(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"", ".", "..", "../outside", "nested/../../outside", "/etc/passwd"} {
		got, err := LocalPath(root, rel)
		if err == nil {
			t.Errorf("LocalPath(%q) = %q, want error", rel, got)
			continue
		}
		if !errors.Is(err, ErrUnsafePath) {
			t.Errorf("LocalPath(%q) error = %v, want ErrUnsafePath", rel, err)
		}
	}

	got, err := LocalPath(root, "nested/file.txt")
	if err != nil {
		t.Fatalf("LocalPath: %v", err)
	}
	if want := filepath.Join(root, "nested", "file.txt"); got != want {
		t.Errorf("LocalPath = %q, want %q", got, want)
	}
}

// TestSymlinksAreRejected covers both the component check of ConfinedPath and
// the confined open: a symlinked file or directory never resolves.
func TestSymlinksAreRejected(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeConfinedFile(t, filepath.Join(outside, "secret.txt"), "secret")

	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "file-link")); err != nil {
		t.Skipf("the machine does not allow symlinks: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "dir-link")); err != nil {
		t.Skipf("the machine does not allow symlinks: %v", err)
	}

	for _, rel := range []string{"file-link", "dir-link", "dir-link/secret.txt"} {
		if got, err := ConfinedPath(root, rel); err == nil || !errors.Is(err, ErrUnsafePath) {
			t.Errorf("ConfinedPath(%q) = %q, %v; want ErrUnsafePath", rel, got, err)
		}
		file, err := OpenConfined(root, rel)
		if err == nil {
			file.Close()
			t.Errorf("OpenConfined(%q) opened a symlinked path", rel)
			continue
		}
		if !errors.Is(err, ErrUnsafePath) {
			t.Errorf("OpenConfined(%q) error = %v, want ErrUnsafePath", rel, err)
		}
	}
}

func TestOpenConfinedReadsTheFile(t *testing.T) {
	root := t.TempDir()
	writeConfinedFile(t, filepath.Join(root, "a", "b.txt"), "content")

	file, err := OpenConfined(root, "a/b.txt")
	if err != nil {
		t.Fatalf("OpenConfined: %v", err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != "content" {
		t.Errorf("content = %q, want %q", data, "content")
	}
}

func TestOpenConfinedMissingFileIsNotExist(t *testing.T) {
	root := t.TempDir()
	file, err := OpenConfined(root, "absent.txt")
	if err == nil {
		file.Close()
		t.Fatal("OpenConfined opened a missing file")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("error = %v, want it to wrap fs.ErrNotExist", err)
	}
}
