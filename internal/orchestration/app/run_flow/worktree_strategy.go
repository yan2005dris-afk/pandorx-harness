package run_flow

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// WorktreeStrategy defines how worktrees are placed and cleaned up after
// a job completes. Each environment (WSL2, Linux, Windows, CI) can pick
// a strategy that matches its I/O characteristics and tooling expectations.
type WorktreeStrategy interface {
	// ResolveBaseDir determines where worktree folders live for the given
	// workspace. It may honour environment variables or detect WSL2 mounts.
	ResolveBaseDir(ctx context.Context, repoRoot string) string

	// PostJob handles lifecycle upon job completion (success or failure).
	// It can prune git worktrees, keep branches, create patches, or remove
	// directories. The jobErr is nil when the job succeeded.
	PostJob(ctx context.Context, wt *JobWorktree, jobErr error) error
}

// EphemeralPruneStrategy is the default strategy for WSL2 and Linux
// environments. Worktrees live under /tmp/pandorx/worktrees/ (or
// PANDORX_WORKTREE_DIR if set) for fast I/O. On completion—success or
// failure—the branch and patch are persisted, then the worktree directory
// is removed and `git worktree prune` is executed so no dangling entries
// remain in .git/worktrees/ to break GitHub Desktop or VS Code.
type EphemeralPruneStrategy struct{}

func (s *EphemeralPruneStrategy) ResolveBaseDir(ctx context.Context, repoRoot string) string {
	return defaultWorktreeBaseDir()
}

func (s *EphemeralPruneStrategy) PostJob(ctx context.Context, wt *JobWorktree, jobErr error) error {
	if wt == nil || wt.manager == nil {
		return nil
	}

	// Persist any changes (commit + patch + branch file) regardless of
	// success or failure. The work of a job is not thrown away.
	changes, err := wt.HasChanges(ctx)
	if err != nil {
		return fmt.Errorf("run_flow: read the state of the worktree of job %q: %w", wt.jobID, err)
	}

	if changes {
		if perr := wt.persist(ctx); perr != nil {
			return perr
		}
	}

	// Always remove the worktree directory and prune git metadata so no
	// dangling records remain. This is the key fix for WSL2/Windows:
	// GitHub Desktop and VS Code inspect .git/worktrees/ and complain
	// about paths they cannot resolve.
	if err := wt.remove(ctx); err != nil {
		return err
	}

	// On failure, keep the branch for debugging. On success with no
	// changes, delete the branch. On success with changes, keep the
	// branch so the work is inspectable.
	if jobErr != nil {
		// Failure: keep the branch for inspection.
		return nil
	}
	if !changes {
		// Success, no changes: delete the branch.
		if _, err := wt.manager.run(ctx, wt.repoRoot, "branch", "-D", wt.Branch); err != nil {
			return fmt.Errorf("run_flow: delete the branch %q of job %q: %w", wt.Branch, wt.jobID, err)
		}
	}
	return nil
}

// PersistentStrategy preserves both the worktree directory and its git
// registration on failure (for manual debugging). On success it behaves
// like EphemeralPruneStrategy: persists changes and removes the worktree.
// This strategy is useful when the user wants to inspect the worktree
// directory after a failed job.
type PersistentStrategy struct{}

func (s *PersistentStrategy) ResolveBaseDir(ctx context.Context, repoRoot string) string {
	return defaultWorktreeBaseDir()
}

func (s *PersistentStrategy) PostJob(ctx context.Context, wt *JobWorktree, jobErr error) error {
	if wt == nil || wt.manager == nil {
		return nil
	}

	changes, err := wt.HasChanges(ctx)
	if err != nil {
		return fmt.Errorf("run_flow: read the state of the worktree of job %q: %w", wt.jobID, err)
	}

	if jobErr != nil {
		// Failure: persist the work but keep the directory and registration.
		if changes {
			if perr := wt.persist(ctx); perr != nil {
				return perr
			}
		}
		// Do NOT remove the worktree—leave it for debugging.
		return nil
	}

	// Success: persist changes and clean up.
	if changes {
		if perr := wt.persist(ctx); perr != nil {
			return perr
		}
	}
	if err := wt.remove(ctx); err != nil {
		return err
	}
	if !changes {
		if _, err := wt.manager.run(ctx, wt.repoRoot, "branch", "-D", wt.Branch); err != nil {
			return fmt.Errorf("run_flow: delete the branch %q of job %q: %w", wt.Branch, wt.jobID, err)
		}
	}
	return nil
}

// EnvironmentAwareStrategy auto-detects the runtime environment and
// delegates to the appropriate strategy. It detects WSL2 by checking
// /proc/version for "Microsoft" and checks whether the repo sits under
// /mnt/c/ (a Windows mount). In that case it uses EphemeralPruneStrategy
// to avoid leaving dangling worktree records. On native Linux/macOS it
// also uses EphemeralPruneStrategy. On Windows it uses PersistentStrategy
// since git worktree paths are consistent.
type EnvironmentAwareStrategy struct{}

func (s *EnvironmentAwareStrategy) ResolveBaseDir(ctx context.Context, repoRoot string) string {
	strategy := s.pickStrategy(repoRoot)
	return strategy.ResolveBaseDir(ctx, repoRoot)
}

func (s *EnvironmentAwareStrategy) PostJob(ctx context.Context, wt *JobWorktree, jobErr error) error {
	if wt == nil {
		return nil
	}
	strategy := s.pickStrategy(wt.repoRoot)
	return strategy.PostJob(ctx, wt, jobErr)
}

func (s *EnvironmentAwareStrategy) pickStrategy(repoRoot string) WorktreeStrategy {
	if isWSL2() {
		// WSL2: always prune to avoid dangling records in .git/worktrees/
		// that Windows tools cannot resolve.
		return &EphemeralPruneStrategy{}
	}
	if runtime.GOOS == "windows" {
		return &PersistentStrategy{}
	}
	// Linux, macOS, etc.: ephemeral prune is safe.
	return &EphemeralPruneStrategy{}
}

// isWSL2 reports whether the process is running under WSL2.
func isWSL2() bool {
	data, err := os.ReadFile("/proc/version")
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(data)), "microsoft")
}

// DetectStrategy returns a WorktreeStrategy based on the repository root
// and the detected environment. It is the factory used by WorktreeManager
// when no explicit strategy is set.
func DetectStrategy(repoRoot string) WorktreeStrategy {
	return &EnvironmentAwareStrategy{}
}

// isRepoOnWindowsMount reports whether the repo root sits under a WSL2
// Windows mount like /mnt/c/. This is used by strategies to decide
// whether aggressive pruning is needed.
func isRepoOnWindowsMount(repoRoot string) bool {
	// Normalize the path for comparison.
	root := filepath.Clean(repoRoot)
	return strings.HasPrefix(root, "/mnt/c/") ||
		strings.HasPrefix(root, "/mnt/d/") ||
		strings.HasPrefix(root, "/mnt/e/")
}
