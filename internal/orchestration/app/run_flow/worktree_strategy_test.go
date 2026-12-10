package run_flow

import (
	"context"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorktreeStrategy_Interface(t *testing.T) {
	// Verify that all strategy types implement the WorktreeStrategy interface.
	var _ WorktreeStrategy = (*EphemeralPruneStrategy)(nil)
	var _ WorktreeStrategy = (*PersistentStrategy)(nil)
	var _ WorktreeStrategy = (*EnvironmentAwareStrategy)(nil)
}

func TestEphemeralPruneStrategy_ResolveBaseDir(t *testing.T) {
	strategy := &EphemeralPruneStrategy{}
	ctx := context.Background()

	t.Run("returns default worktree base dir", func(t *testing.T) {
		// Unset the env var for this test.
		old := os.Getenv("PANDORX_WORKTREE_DIR")
		os.Unsetenv("PANDORX_WORKTREE_DIR")
		t.Cleanup(func() {
			if old != "" {
				os.Setenv("PANDORX_WORKTREE_DIR", old)
			}
		})

		dir := strategy.ResolveBaseDir(ctx, "/some/repo")
		want := filepath.Join(storage.DefaultStorageRoot(), "worktrees")
		if dir != want {
			t.Errorf("ResolveBaseDir = %q, want %q", dir, want)
		}
	})

	t.Run("honours PANDORX_WORKTREE_DIR", func(t *testing.T) {
		custom := t.TempDir()
		t.Setenv("PANDORX_WORKTREE_DIR", custom)

		dir := strategy.ResolveBaseDir(ctx, "/some/repo")
		if dir != custom {
			t.Errorf("ResolveBaseDir = %q, want %q", dir, custom)
		}
	})
}

func TestPersistentStrategy_ResolveBaseDir(t *testing.T) {
	strategy := &PersistentStrategy{}
	ctx := context.Background()

	old := os.Getenv("PANDORX_WORKTREE_DIR")
	os.Unsetenv("PANDORX_WORKTREE_DIR")
	t.Cleanup(func() {
		if old != "" {
			os.Setenv("PANDORX_WORKTREE_DIR", old)
		}
	})

	dir := strategy.ResolveBaseDir(ctx, "/some/repo")
	want := filepath.Join(storage.DefaultStorageRoot(), "worktrees")
	if dir != want {
		t.Errorf("ResolveBaseDir = %q, want %q", dir, want)
	}
}

func TestEnvironmentAwareStrategy_ResolveBaseDir(t *testing.T) {
	strategy := &EnvironmentAwareStrategy{}
	ctx := context.Background()

	old := os.Getenv("PANDORX_WORKTREE_DIR")
	os.Unsetenv("PANDORX_WORKTREE_DIR")
	t.Cleanup(func() {
		if old != "" {
			os.Setenv("PANDORX_WORKTREE_DIR", old)
		}
	})

	dir := strategy.ResolveBaseDir(ctx, "/some/repo")
	want := filepath.Join(storage.DefaultStorageRoot(), "worktrees")
	if dir != want {
		t.Errorf("ResolveBaseDir = %q, want %q", dir, want)
	}
}

func TestDetectStrategy(t *testing.T) {
	strategy := DetectStrategy("/some/repo")
	if strategy == nil {
		t.Fatal("DetectStrategy returned nil")
	}

	ctx := context.Background()
	dir := strategy.ResolveBaseDir(ctx, "/some/repo")
	if dir == "" {
		t.Error("DetectStrategy.ResolveBaseDir returned empty string")
	}
}

func TestEphemeralPruneStrategy_PostJob_NilWorktree(t *testing.T) {
	strategy := &EphemeralPruneStrategy{}
	ctx := context.Background()

	// nil worktree should not panic.
	err := strategy.PostJob(ctx, nil, nil)
	if err != nil {
		t.Errorf("PostJob(nil, nil) = %v, want nil", err)
	}
	err = strategy.PostJob(ctx, nil, assertAnError{})
	if err != nil {
		t.Errorf("PostJob(nil, error) = %v, want nil", err)
	}
}

func TestPersistentStrategy_PostJob_NilWorktree(t *testing.T) {
	strategy := &PersistentStrategy{}
	ctx := context.Background()

	err := strategy.PostJob(ctx, nil, nil)
	if err != nil {
		t.Errorf("PostJob(nil, nil) = %v, want nil", err)
	}
}

func TestEnvironmentAwareStrategy_PostJob_NilWorktree(t *testing.T) {
	strategy := &EnvironmentAwareStrategy{}
	ctx := context.Background()

	err := strategy.PostJob(ctx, nil, nil)
	if err != nil {
		t.Errorf("PostJob(nil, nil) = %v, want nil", err)
	}
}

func TestWorktreeManager_SetStrategy(t *testing.T) {
	repo := initTestGitRepo(t)
	mgr := NewWorktreeManager(repo)

	// Default strategy is set.
	if mgr.Strategy() == nil {
		t.Error("default strategy is nil")
	}

	// Override with explicit strategy.
	custom := &EphemeralPruneStrategy{}
	mgr.SetStrategy(custom)
	if mgr.Strategy() != custom {
		t.Error("SetStrategy did not take effect")
	}

	// Setting nil should not clear the strategy.
	mgr.SetStrategy(nil)
	if mgr.Strategy() == nil {
		t.Error("SetStrategy(nil) should not clear the strategy")
	}
}

func TestWorktreeManager_CreateWithOptions_UsesStrategyBaseDir(t *testing.T) {
	ctx := context.Background()
	repo := initTestGitRepo(t)

	// Set a custom worktree dir via env.
	customBase := t.TempDir()
	t.Setenv("PANDORX_WORKTREE_DIR", customBase)

	mgr := NewWorktreeManager(repo)
	wt, err := mgr.CreateWithOptions(ctx, WorktreeOptions{
		JobID: "job-strategy-base",
		Task:  "Test strategy base dir",
	})
	if err != nil {
		t.Fatalf("CreateWithOptions: %v", err)
	}
	defer func() { _ = wt.Cleanup(ctx) }()

	// The worktree dir should be under the custom base.
	if !strings.HasPrefix(wt.Dir, customBase) {
		t.Errorf("worktree dir %q should start with %q", wt.Dir, customBase)
	}
}

func TestJobWorktree_HandlePostJob_NilWorktree(t *testing.T) {
	ctx := context.Background()

	// nil worktree should not panic.
	err := (*JobWorktree)(nil).HandlePostJob(ctx, nil)
	if err != nil {
		t.Errorf("HandlePostJob(nil, nil) = %v, want nil", err)
	}
}

func TestJobWorktree_HandlePostJob_WithStrategy(t *testing.T) {
	ctx := context.Background()
	repo := initTestGitRepo(t)

	mgr := NewWorktreeManager(repo)
	mgr.SetStrategy(&EphemeralPruneStrategy{})

	wt, err := mgr.CreateWithOptions(ctx, WorktreeOptions{
		JobID: "job-handle-postjob",
		Task:  "Test HandlePostJob with strategy",
	})
	if err != nil {
		t.Fatalf("CreateWithOptions: %v", err)
	}

	// Write a change so HasChanges returns true.
	if err := os.WriteFile(filepath.Join(wt.Dir, "test.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	// HandlePostJob with success (nil error) should persist and clean up.
	err = wt.HandlePostJob(ctx, nil)
	if err != nil {
		t.Fatalf("HandlePostJob(ctx, nil) = %v", err)
	}

	// Verify the worktree directory is removed (EphemeralPruneStrategy always removes).
	if _, statErr := os.Stat(wt.Dir); !os.IsNotExist(statErr) {
		t.Error("worktree directory should be removed after HandlePostJob with EphemeralPruneStrategy")
	}

	// Verify the patch was written.
	base := filepath.Join(repo, ".pandorx", "worktrees")
	patchPath := filepath.Join(base, "job-handle-postjob.patch")
	if _, statErr := os.Stat(patchPath); statErr != nil {
		t.Errorf("patch file should exist at %q: %v", patchPath, statErr)
	}
}

func TestJobWorktree_HandlePostJob_Failure_PreservesBranch(t *testing.T) {
	ctx := context.Background()
	repo := initTestGitRepo(t)

	mgr := NewWorktreeManager(repo)
	mgr.SetStrategy(&EphemeralPruneStrategy{})

	wt, err := mgr.CreateWithOptions(ctx, WorktreeOptions{
		JobID: "job-handle-postjob-fail",
		Task:  "Test HandlePostJob on failure",
	})
	if err != nil {
		t.Fatalf("CreateWithOptions: %v", err)
	}

	// Write a change.
	if err := os.WriteFile(filepath.Join(wt.Dir, "test.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	// HandlePostJob with an error should persist but keep the branch.
	err = wt.HandlePostJob(ctx, os.ErrInvalid)
	if err != nil {
		t.Fatalf("HandlePostJob(ctx, error) = %v", err)
	}

	// Verify the branch still exists (EphemeralPruneStrategy keeps branch on failure).
	if !mgr.branchExists(ctx, repo, wt.Branch) {
		t.Error("branch should exist after HandlePostJob with error (failure preserves branch)")
	}
}

func TestJobWorktree_HandlePostJob_PersistentStrategy_Failure(t *testing.T) {
	ctx := context.Background()
	repo := initTestGitRepo(t)

	mgr := NewWorktreeManager(repo)
	mgr.SetStrategy(&PersistentStrategy{})

	wt, err := mgr.CreateWithOptions(ctx, WorktreeOptions{
		JobID: "job-persistent-fail",
		Task:  "Test PersistentStrategy on failure",
	})
	if err != nil {
		t.Fatalf("CreateWithOptions: %v", err)
	}

	// Write a change.
	if err := os.WriteFile(filepath.Join(wt.Dir, "test.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	// HandlePostJob with error: PersistentStrategy keeps the directory.
	err = wt.HandlePostJob(ctx, os.ErrInvalid)
	if err != nil {
		t.Fatalf("HandlePostJob(ctx, error) = %v", err)
	}

	// Directory should still exist.
	if _, statErr := os.Stat(wt.Dir); os.IsNotExist(statErr) {
		t.Error("PersistentStrategy should keep the worktree directory on failure")
	}
}

func TestIsRepoOnWindowsMount(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"/mnt/c/Users/test/project", true},
		{"/mnt/d/data/repo", true},
		{"/mnt/e/backup/repo", true},
		{"/home/user/project", false},
		{"/tmp/pandorx/worktrees", false},
		{"/mnt/fake/repo", false},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			got := isRepoOnWindowsMount(tc.path)
			if got != tc.want {
				t.Errorf("isRepoOnWindowsMount(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

// assertAnError is a tiny sentinel error for tests.
type assertAnError struct{}

func (assertAnError) Error() string { return "test error" }
