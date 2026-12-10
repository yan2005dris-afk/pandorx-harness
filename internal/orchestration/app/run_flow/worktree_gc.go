package run_flow

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CollectOrphanWorktrees removes the orphan worktrees directly under base: a
// directory whose .git file points at a gitdir that no longer exists, because
// the repository it was created from is gone. Nothing else is touched: a
// worktree whose repository exists is kept even when it is clean (its job may
// still be running), and a directory that is not a worktree is not ours to
// judge. With dryRun it only reports what it would remove. A missing base is
// not an error.
func CollectOrphanWorktrees(base string, dryRun bool) ([]string, error) {
	entries, err := os.ReadDir(base)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("run_flow: read the worktrees directory: %w", err)
	}
	var removed []string
	var errs []error
	for _, entry := range entries {
		if !entry.IsDir() { // symlinks and files are never followed or removed
			continue
		}
		dir := filepath.Join(base, entry.Name())
		gitdir, ok := worktreeGitdir(dir)
		if !ok {
			continue
		}
		if _, err := os.Stat(gitdir); err == nil || !errors.Is(err, os.ErrNotExist) {
			continue // the repository still knows this worktree, or we cannot tell
		}
		if !dryRun {
			if err := os.RemoveAll(dir); err != nil {
				errs = append(errs, fmt.Errorf("remove orphan worktree %s: %w", dir, err))
				continue
			}
		}
		removed = append(removed, dir)
	}
	return removed, errors.Join(errs...)
}

// worktreeGitdir reads the gitdir a linked worktree's .git file points at.
func worktreeGitdir(dir string) (string, bool) {
	f, err := os.Open(filepath.Join(dir, ".git"))
	if err != nil {
		return "", false
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", false // a .git directory is a full repository, not a linked worktree
	}
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return "", false
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "gitdir: ")
	if !ok || gitdir == "" {
		return "", false
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(dir, gitdir)
	}
	return gitdir, true
}

// WorktreeBaseDir is the directory where job worktrees are created.
func WorktreeBaseDir() string { return defaultWorktreeBaseDir() }
