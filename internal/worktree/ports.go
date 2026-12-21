package worktree

import (
	"context"
	"io/fs"
)

// WorkspaceFiles reads workspace metadata needed to build delegation prompts and tickets.
type WorkspaceFiles interface {
	Lstat(string) (fs.FileInfo, error)
	ReadFile(string) ([]byte, error)
	Stat(string) (fs.FileInfo, error)
}

// TicketWorktreeRequest describes an isolated ticket workspace to prepare.
type TicketWorktreeRequest struct {
	WorkspaceDir string
	TicketSlug   string
	Task         string
	BaseBranch   string
	Resume       bool
}

// TicketWorktree is the Git workspace prepared for a ticket delegation.
type TicketWorktree struct {
	Dir     string
	Branch  string
	BaseSHA string
}

// TicketWorktreeFactory prepares a ticket branch and its isolated workspace.
type TicketWorktreeFactory interface {
	CreateTicketWorktree(context.Context, TicketWorktreeRequest) (TicketWorktree, error)
}
