package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newJobPruneCmd() *cobra.Command {
	var workspace, before string
	var apply, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Delete terminal job history older than an explicit cutoff",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cutoff, err := time.Parse(time.RFC3339, strings.TrimSpace(before))
			if err != nil {
				return fmt.Errorf("job prune: --before must be an RFC3339 time: %w", err)
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}
			dbPath := workerDBPath(dir)
			var db *platsqlite.DB
			if apply {
				db, err = platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
			} else {
				db, err = platsqlite.OpenReadOnly(dbPath)
			}
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer func() { _ = db.Close() }()
			report, err := projectsqlite.NewDelegateJobRepositorySQLite(db.DB).PruneJobs(ctx, cutoff, apply)
			if err != nil {
				return err
			}
			if jsonOutput {
				return writeJSON(cmd, report)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "before=%s applied=%t jobs=%d attempts=%d events=%d\n",
				report.Before.Format(time.RFC3339), report.Applied, report.Jobs, report.Attempts, report.Events)
			return err
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().StringVar(&before, "before", "", "cutoff; only history older than this RFC3339 time is pruned (required)")
	cmd.Flags().BoolVar(&apply, "apply", false, "delete the matching history (default is a dry run)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit JSON")
	_ = cmd.MarkFlagRequired("before")
	return cmd
}
