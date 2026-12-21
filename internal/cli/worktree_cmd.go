package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/worktree"
)

// newWorktreeCmd returns `pandorx worktree`, the maintenance of job worktrees.
func newWorktreeCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "worktree",
		Short: "Maintain the worktrees of delegation jobs",
	}
	var dryRun, terminal, apply bool
	var olderThan time.Duration
	var workspace string
	gc := &cobra.Command{
		Use:   "gc",
		Short: "Remove orphan job worktrees and, with --terminal, worktrees of terminal Jobs",
		Long: "Remove the job worktrees whose source repository is gone. A worktree whose " +
			"repository still exists is never touched by that sweep, even when it is clean.\n\n" +
			"With --terminal it also inspects the worktrees of this workspace: a worktree is " +
			"removed only when its Job is terminal, older than --older-than and mapped by durable " +
			"evidence. Before removing it, the complete patch and the branch are written under " +
			".pandorx/worktrees/; if that fails, the worktree is kept. Branches are never deleted, " +
			"and worktrees of live Jobs or of tickets are never touched.\n\n" +
			"With --terminal the default is a dry run: pass --apply to remove anything.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if olderThan < 0 {
				return fmt.Errorf("worktree gc: --older-than cannot be negative")
			}
			if apply && !terminal {
				return fmt.Errorf("worktree gc: --apply requires --terminal")
			}
			if dryRun && apply {
				return fmt.Errorf("worktree gc: --dry-run and --apply are mutually exclusive")
			}
			out := cmd.OutOrStdout()
			if !terminal {
				return collectOrphanWorktrees(out, dryRun)
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			dbPath := workerDBPath(dir)
			db, err := sqlite.OpenReadOnly(dbPath)
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer func() { _ = db.Close() }()
			// The orphan sweep is safe in the same pass; it never touches a worktree
			// whose repository exists.
			if err := collectOrphanWorktrees(out, dryRun || !apply); err != nil {
				return err
			}
			repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
			now := time.Now().UTC()
			report, gcErr := worktree.CollectTerminalWorktrees(cmd.Context(), worktree.TerminalGCOptions{
				BaseDir:   worktree.WorktreeBaseDir(),
				RepoRoot:  dir,
				OlderThan: olderThan,
				DryRun:    !apply,
				Now:       now,
				Jobs: func(ctx context.Context, id string) (worktree.JobSnapshot, bool, error) {
					job, err := repo.Get(ctx, id)
					if errors.Is(err, jobs.ErrNotFound) {
						return worktree.JobSnapshot{}, false, nil
					}
					if err != nil {
						return worktree.JobSnapshot{}, false, err
					}
					return worktree.JobSnapshot{
						ID:         job.ID,
						State:      job.State,
						Terminal:   jobs.DelegateJobState(job.State).Terminal(),
						FinishedAt: job.FinishedAt,
						LeaseAlive: !job.LeaseExpiresAt.IsZero() && job.LeaseExpiresAt.After(now),
					}, true, nil
				},
				LogJob: jobs.AppendJobLog,
			})
			writeTerminalGCReport(out, report, !apply, olderThan)
			return gcErr
		},
	}
	gc.Flags().BoolVar(&dryRun, "dry-run", false, "report what would be removed without removing it")
	gc.Flags().BoolVar(&terminal, "terminal", false, "also inspect worktrees of terminal Jobs (dry run unless --apply)")
	gc.Flags().BoolVar(&apply, "apply", false, "remove the eligible worktrees (requires --terminal)")
	gc.Flags().DurationVar(&olderThan, "older-than", 168*time.Hour, "minimum age of a terminal Job's worktree")
	gc.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	c.AddCommand(gc)
	return c
}

// collectOrphanWorktrees removes (or with dryRun lists) the orphan worktrees
// under the job worktrees directory and reports the count to out.
func collectOrphanWorktrees(out io.Writer, dryRun bool) error {
	base := worktree.WorktreeBaseDir()
	removed, err := worktree.CollectOrphanWorktrees(base, dryRun)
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

// writeTerminalGCReport renders one line per inspected worktree and the
// counters. It names every keep reason so an operator can decide what to do.
func writeTerminalGCReport(out io.Writer, report worktree.TerminalGCReport, dryRun bool, olderThan time.Duration) {
	for _, item := range report.Items {
		action := "keep"
		switch item.Outcome {
		case worktree.TerminalGCWouldRemove:
			action = "would remove"
		case worktree.TerminalGCRemoved:
			action = "removed"
		case worktree.TerminalGCFailed:
			action = "failed"
		}
		fields := []string{fmt.Sprintf("  %-12s %s", action, item.Dir)}
		if item.JobID != "" {
			fields = append(fields, "job="+item.JobID)
		}
		if item.State != "" {
			fields = append(fields, "state="+item.State)
		}
		if item.Age != 0 {
			fields = append(fields, "age="+item.Age.Round(time.Minute).String())
		}
		if item.Reason != "" {
			fields = append(fields, "reason="+item.Reason)
		}
		if item.Branch != "" {
			fields = append(fields, "branch="+item.Branch)
		}
		if item.Patch != "" {
			fields = append(fields, "patch="+item.Patch)
		}
		if item.Err != nil {
			fields = append(fields, fmt.Sprintf("error=%q", item.Err.Error()))
		}
		_, _ = fmt.Fprintln(out, strings.Join(fields, " "))
	}
	suffix := ""
	if dryRun {
		suffix = " (dry run; use --apply)"
	}
	_, _ = fmt.Fprintf(out, "worktree gc: kept %d, would remove %d, removed %d, failed %d under %s (older-than=%s)%s\n",
		report.Kept, report.WouldRemove, report.Removed, report.Failed, report.BaseDir, olderThan, suffix)
}
