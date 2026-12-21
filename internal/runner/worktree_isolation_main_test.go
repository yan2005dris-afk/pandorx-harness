package runner_test

import (
	"fmt"
	"os"
	"testing"
)

// TestMain keeps job worktrees created by these tests out of the real
// worktrees directory: without it every run left orphans behind.
func TestMain(m *testing.M) {
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_PREFIX"} {
		_ = os.Unsetenv(key)
	}
	dir, err := os.MkdirTemp("", "pandorx-test-worktrees-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "worktree isolation:", err)
		os.Exit(1)
	}
	os.Setenv("PANDORX_WORKTREE_DIR", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
