package run_flow

import (
	"fmt"
	"strings"
)

// WorktreeRetention is what a worker does with the worktree of a cancelled
// job once the cancellation is confirmed.
//
// Preserving is the diagnostic option and the default: the worktree and its
// branch stay on disk so the partial work and the logs of the cancelled job
// can be inspected. Cleaning is the maintenance option: the worktree is
// removed, an empty branch is deleted, and a branch that carries work is kept
// with a patch so nothing unread is discarded.
type WorktreeRetention string

const (
	// WorktreeRetentionPreserve keeps the worktree and the branch of a
	// cancelled job for diagnosis. It is the default.
	WorktreeRetentionPreserve WorktreeRetention = "preserve"
	// WorktreeRetentionCleanup removes the worktree of a cancelled job as
	// maintenance. Work left on the branch is persisted before removal.
	WorktreeRetentionCleanup WorktreeRetention = "cleanup"
)

// ParseWorktreeRetention validates the value of the worker flag. The empty
// value is the default, preserve.
func ParseWorktreeRetention(value string) (WorktreeRetention, error) {
	switch policy := WorktreeRetention(strings.TrimSpace(value)); policy {
	case "", WorktreeRetentionPreserve:
		return WorktreeRetentionPreserve, nil
	case WorktreeRetentionCleanup:
		return WorktreeRetentionCleanup, nil
	default:
		return "", fmt.Errorf("unknown worktree retention %q: use %q to keep the worktree for diagnosis or %q to remove it as maintenance", value, WorktreeRetentionPreserve, WorktreeRetentionCleanup)
	}
}
