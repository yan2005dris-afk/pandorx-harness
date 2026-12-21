package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceObserverSeesWhatChanges(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(dir string)
		same   bool
	}{
		{"nothing", func(string) {}, true},
		{"a new file", func(d string) { write(t, filepath.Join(d, "a.go"), "x") }, false},
		{"an edited file", func(d string) { write(t, filepath.Join(d, "seed.go"), "changed") }, false},
		{"a deleted file", func(d string) { _ = os.Remove(filepath.Join(d, "seed.go")) }, false},
		{"the ticket dir is ignored", func(d string) { write(t, filepath.Join(d, ".pandorx", "t.md"), "x") }, true},
		{"git internals are ignored", func(d string) { write(t, filepath.Join(d, ".git", "HEAD"), "x") }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, filepath.Join(dir, "seed.go"), "seed")
			o := WorkspaceObserverFS{}
			before, err := o.Observe(dir)
			if err != nil {
				t.Fatal(err)
			}
			tc.mutate(dir)
			after, err := o.Observe(dir)
			if err != nil {
				t.Fatal(err)
			}
			if (before == after) != tc.same {
				t.Fatalf("same = %v, want %v", before == after, tc.same)
			}
		})
	}
}

func TestWorkspaceObserverRefusesAMissingDirectory(t *testing.T) {
	if _, err := (WorkspaceObserverFS{}).Observe(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("want an error")
	}
}
