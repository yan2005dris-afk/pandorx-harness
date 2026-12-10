package git

import (
	"context"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// TicketWorktreeFactoryGit prepares persistent per-ticket Git worktrees.
type TicketWorktreeFactoryGit struct{}

var _ delegate.TicketWorktreeFactory = TicketWorktreeFactoryGit{}

func (TicketWorktreeFactoryGit) CreateTicketWorktree(ctx context.Context, req delegate.TicketWorktreeRequest) (delegate.TicketWorktree, error) {
	dir, err := storage.TicketWorktreePath(req.WorkspaceDir, req.TicketSlug)
	if err != nil {
		return delegate.TicketWorktree{}, err
	}
	base := req.BaseBranch
	if base == "" {
		base = "develop"
	}
	manager := run_flow.NewWorktreeManager(req.WorkspaceDir)
	worktree, err := manager.CreateWithOptions(ctx, run_flow.WorktreeOptions{
		JobID:      "ticket-" + req.TicketSlug,
		Task:       req.Task,
		TicketID:   req.TicketSlug,
		BaseBranch: base,
		BranchName: run_flow.TicketBranchName(req.TicketSlug, req.Task),
		Directory:  dir,
		Resume:     req.Resume,
	})
	if err != nil {
		return delegate.TicketWorktree{}, fmt.Errorf("git: prepare ticket %q: %w", req.TicketSlug, err)
	}
	return delegate.TicketWorktree{Dir: worktree.Dir, Branch: worktree.Branch, BaseSHA: worktree.BaseSHA()}, nil
}
