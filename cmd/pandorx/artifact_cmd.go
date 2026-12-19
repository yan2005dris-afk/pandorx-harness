package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// artifactRetention declares each owner's class. Owners next to the database
// share one root, so every live reference of every owner is protected; the
// class decides what happens to unreferenced content.
var artifactRetention = map[string]sdomain.ArtifactRetention{
	orchsqlite.LineageArtifactOwner: sdomain.ArtifactRetentionPrunable,
	run_flow.ContextManifestOwner:   sdomain.ArtifactRetentionDurable,
}

// newArtifactCmd returns `pandorx artifact`, the maintenance of the stores.
func newArtifactCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "artifact", Short: "Maintain the content-addressed artifact stores"}
	cmd.AddCommand(newArtifactPruneCmd())
	return cmd
}

func newArtifactPruneCmd() *cobra.Command {
	var workspace, owner, before string
	var apply, force, jsonOutput bool
	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Delete stored artifacts older than an explicit cutoff",
		Long: `Delete stored artifacts older than an explicit cutoff, respecting retention.

Without --apply it only reports (dry run). Live references are protected;
--force breaks them, prints each one and is the only way to prune a durable
store. job prune and trace prune do not prune artifacts; the materialized
.pandorx/{outputs,tickets,worktrees}, logs, lineages and steps have no prune.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cutoff, err := time.Parse(time.RFC3339, strings.TrimSpace(before))
			if err != nil {
				return fmt.Errorf("artifact prune: --before must be an RFC3339 time: %w", err)
			}
			retention, known := artifactRetention[owner]
			if !known {
				return fmt.Errorf("artifact prune: unknown owner %q (known: context, lineage)", owner)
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
			db, err := platsqlite.OpenReadOnly(dbPath)
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer func() { _ = db.Close() }()
			references, err := orchsqlite.NewArtifactReferenceIndexSQLite(db).References(ctx)
			if err != nil {
				return err
			}
			store, err := storage.NewArtifactStore(orchsqlite.ContextManifestRoot(dbPath), owner)
			if err != nil {
				return err
			}
			report, err := store.Prune(storage.PruneOptions{
				Before:     cutoff,
				Apply:      apply,
				Force:      force,
				Retention:  retention,
				References: references,
			})
			if jsonOutput {
				if writeErr := writeJSON(cmd, report); writeErr != nil {
					return writeErr
				}
				return err
			}
			if _, writeErr := fmt.Fprintf(cmd.OutOrStdout(),
				"before=%s applied=%t owner=%s retention=%s scanned=%d would_prune=%d pruned=%d protected=%d\n",
				report.Before.Format(time.RFC3339), report.Applied, report.Owner, report.Retention,
				report.Scanned, report.WouldPrune, report.Pruned, report.Protected); writeErr != nil {
				return writeErr
			}
			for _, ref := range report.BrokenReferences {
				if _, writeErr := fmt.Fprintf(cmd.OutOrStdout(), "breaks %s reference to %s at %s\n", ref.Owner, ref.Hash, ref.Source); writeErr != nil {
					return writeErr
				}
			}
			return err
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().StringVar(&owner, "owner", "", "artifact owner whose retention applies: lineage or context (required)")
	cmd.Flags().StringVar(&before, "before", "", "cutoff; only objects modified before this RFC3339 time are pruned (required)")
	cmd.Flags().BoolVar(&apply, "apply", false, "delete the matching artifacts (default is a dry run)")
	cmd.Flags().BoolVar(&force, "force", false, "break live references and prune durable content; prints what it breaks")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit JSON")
	_ = cmd.MarkFlagRequired("owner")
	_ = cmd.MarkFlagRequired("before")
	return cmd
}
