package main

import (
	"context"
	"errors"
	"fmt"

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

// cancelledWorktreeState applies the retention policy to the worktree of a
// job whose cancellation was confirmed. It returns the state recorded in the
// job log: preserved, cleaned, or cleanup_failed together with the error.
//
// Preserving is the diagnostic option: the worktree and its branch stay on
// disk for inspection. Cleaning is the maintenance option: the worktree is
// removed and an empty branch is deleted; a branch that carries the job's
// work is kept with a patch, so cleanup never discards unread work.
//
// Ticket worktrees and worktrees kept for a review pause are durable
// artifacts: they are never removed here, whatever the policy.
func cancelledWorktreeState(ctx context.Context, wt *run_flow.JobWorktree, policy run_flow.WorktreeRetention, keepForReview, ticket bool) (string, error) {
	if wt == nil {
		return "", nil
	}
	if keepForReview || ticket {
		return "preserved", nil
	}
	if policy != run_flow.WorktreeRetentionCleanup {
		return "preserved", nil
	}
	if err := wt.Cleanup(ctx); err != nil {
		return "cleanup_failed", err
	}
	return "cleaned", nil
}

// worktreeRetentionLine renders the one line recorded for the worktree of a
// cancelled job. A cleanup failure is recorded with its state, never
// propagated: the cancellation is already confirmed, and a leftover directory
// must not turn it into a failure of the job or of the worker.
func worktreeRetentionLine(jobID, state string, wt *run_flow.JobWorktree, cleanupErr error) string {
	switch {
	case cleanupErr != nil:
		return fmt.Sprintf("job=%s worktree_state=%s error=%q", jobID, state, cleanupErr.Error())
	case state == "cleaned":
		return fmt.Sprintf("job=%s worktree_state=cleaned", jobID)
	case wt != nil:
		return fmt.Sprintf("job=%s worktree_state=preserved branch=%s worktree=%s", jobID, wt.Branch, wt.Dir)
	default:
		return fmt.Sprintf("job=%s worktree_state=preserved", jobID)
	}
}
