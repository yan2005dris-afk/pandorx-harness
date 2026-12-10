package main

import (
	"context"
	"errors"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

var errNotGitWorkspace = errors.New("worker: workspace is not a git repository")

type jobWorktree struct {
	inner  *run_flow.JobWorktree
	path   string
	branch string
}

type worktreeFinishResult struct {
	Committed bool
	Branch    string
}

func prepareJobWorktree(ctx context.Context, workspaceDir, jobID string) (*jobWorktree, error) {
	mgr := run_flow.NewWorktreeManager(workspaceDir)
	wt, err := mgr.Create(ctx, jobID)
	if err != nil {
		if errors.Is(err, run_flow.ErrNotGitRepository) {
			return nil, errNotGitWorkspace
		}
		return nil, err
	}
	return &jobWorktree{
		inner:  wt,
		path:   wt.Dir,
		branch: wt.Branch,
	}, nil
}

func (w *jobWorktree) finish(ctx context.Context) (worktreeFinishResult, error) {
	if w == nil || w.inner == nil {
		return worktreeFinishResult{}, nil
	}
	hasChanges, err := w.inner.HasChanges(ctx)
	if err != nil {
		_ = w.inner.Cleanup(ctx)
		return worktreeFinishResult{}, err
	}
	if err := w.inner.Cleanup(ctx); err != nil {
		return worktreeFinishResult{}, err
	}
	return worktreeFinishResult{
		Committed: hasChanges,
		Branch:    w.branch,
	}, nil
}
