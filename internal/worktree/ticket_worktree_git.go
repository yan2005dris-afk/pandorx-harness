package worktree

import (
	"context"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// TicketWorktreeFactoryGit prepares persistent per-ticket Git worktrees.
type TicketWorktreeFactoryGit struct{}

var _ TicketWorktreeFactory = TicketWorktreeFactoryGit{}

func (TicketWorktreeFactoryGit) CreateTicketWorktree(ctx context.Context, req TicketWorktreeRequest) (TicketWorktree, error) {
	dir, err := storage.TicketWorktreePath(req.WorkspaceDir, req.TicketSlug)
	if err != nil {
		return TicketWorktree{}, err
	}
	base := req.BaseBranch
	if base == "" {
		base = "develop"
	}
	manager := NewWorktreeManager(req.WorkspaceDir)
	worktree, err := manager.CreateWithOptions(ctx, WorktreeOptions{
		JobID:      "ticket-" + req.TicketSlug,
		Task:       req.Task,
		TicketID:   req.TicketSlug,
		BaseBranch: base,
		BranchName: TicketBranchName(req.TicketSlug, req.Task),
		Directory:  dir,
		Resume:     req.Resume,
	})
	if err != nil {
		return TicketWorktree{}, fmt.Errorf("git: prepare ticket %q: %w", req.TicketSlug, err)
	}
	return TicketWorktree{Dir: worktree.Dir, Branch: worktree.Branch, BaseSHA: worktree.BaseSHA()}, nil
}
