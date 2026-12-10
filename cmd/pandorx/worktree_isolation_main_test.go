package main

import (
	"fmt"
	"os"
	"testing"
)

// TestMain keeps job worktrees and project databases created by these tests
// out of the real ~/.pandorx directory: without it every run left orphans
// (like 001-<hash> projects from t.TempDir()) behind.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "pandorx-test-worktrees-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "worktree isolation:", err)
		os.Exit(1)
	}
	homeDir, err := os.MkdirTemp("", "pandorx-test-home-")
	if err != nil {
		_ = os.RemoveAll(dir)
		fmt.Fprintln(os.Stderr, "pandorx home isolation:", err)
		os.Exit(1)
	}
	os.Setenv("PANDORX_WORKTREE_DIR", dir)
	os.Setenv("PANDORX_HOME", homeDir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	_ = os.RemoveAll(homeDir)
	os.Exit(code)
}
