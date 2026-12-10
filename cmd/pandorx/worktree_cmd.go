package main

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// newWorktreeCmd returns `pandorx worktree`, the maintenance of job worktrees.
func newWorktreeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "worktree",
		Short: "Maintain the worktrees of delegation jobs",
	}
	var dryRun bool
	gc := &cobra.Command{
		Use:   "gc",
		Short: "Remove orphan job worktrees whose repository no longer exists",
		Long: "Remove the job worktrees whose source repository is gone. A worktree whose " +
			"repository still exists is never touched, even when it is clean.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return collectOrphanWorktrees(cmd.OutOrStdout(), dryRun)
		},
	}
	gc.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be removed without removing it")
	c.AddCommand(gc)
	return c
}

// collectOrphanWorktrees removes (or with dryRun lists) the orphan worktrees
// under the job worktrees directory and reports the count to out.
func collectOrphanWorktrees(out io.Writer, dryRun bool) error {
	base := run_flow.WorktreeBaseDir()
	removed, err := run_flow.CollectOrphanWorktrees(base, dryRun)
	verb := "removed"
	if dryRun {
		verb = "would remove"
	}
	for _, dir := range removed {
		_, _ = fmt.Fprintf(out, "  %s\n", dir)
	}
	_, _ = fmt.Fprintf(out, "worktree gc: %s %d orphan worktree(s) under %s\n", verb, len(removed), base)
	return err
}
