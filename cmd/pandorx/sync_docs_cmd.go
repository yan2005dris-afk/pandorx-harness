package main

import (
	"context"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	projectcontext7 "github.com/yan2005dris-afk/pandorx/internal/project/adapters/context7"
	projectfs "github.com/yan2005dris-afk/pandorx/internal/project/adapters/fs"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/inspect"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
	"strings"
)

// newSyncDocsCmd returns `pandorx sync-docs [techs...]`: it syncs the cached
// documentation for the given technologies, or for every technology detected
// in the current workspace when none are given. When no arguments are provided,
// it combines technologies from the workspace inspection and the project's
// persisted architectural decisions (the 8 onboarding stages).
func newSyncDocsCmd() *cobra.Command {
	var force bool
	var dbPath string
	cmd := &cobra.Command{
		Use:   "sync-docs [techs...]",
		Short: "Sync cached technology documentation (Context7)",
		Long: `sync-docs downloads the documentation of the given technologies
into the shared knowledge cache (~/.pandorx/knowledge/knowledge.db).

With no arguments it inspects the current workspace and syncs every
detected dependency. Failures are reported as warnings and never block.`,

		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := platsqlite.Open(dbPath, platsqlite.ScopeKnowledge)
			if err != nil {
				return err
			}
			defer db.Close()

			techs := args
			if len(techs) == 0 {
				wd := mustWd()
				// Inspect the workspace.
				inspection, err := projectfs.NewWorkspaceInspectorFS().Read(context.Background(), wd)
				if err != nil {
					return fmt.Errorf("sync-docs: inspect: %w", err)
				}
				techs = inspect.TechnologiesFromInspection(inspection)

				// Also merge technologies from persisted architectural decisions in the project DB.
				if projDBPath, err := storage.ProjectDBPath(wd); err == nil {
					if db2, err := platsqlite.Open(projDBPath); err == nil {
						decisions, decErr := projectsqlite.NewProjectRepositorySQLite(db2).ListDecisions(context.Background())
						_ = db2.Close()
						if decErr == nil && len(decisions) > 0 {
							decisionsPtr := make([]*project.Decision, len(decisions))
							for i := range decisions {
								decisionsPtr[i] = &decisions[i]
							}
							decisionTechs := inspect.TechnologiesFromDecisions(decisionsPtr)
							seen := map[string]bool{}
							var combined []string
							for _, t := range append(techs, decisionTechs...) {
								t = strings.TrimSpace(t)
								if t != "" && !seen[t] {
									seen[t] = true
									combined = append(combined, t)
								}
							}
							techs = combined
						}
					}
				}
				if len(techs) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "no technologies detected in the workspace")
					return nil
				}
			}

			results, err := syncTechnologyDocs(context.Background(), db, techs, force)
			if err != nil {
				return err
			}
			for _, result := range results {
				switch {
				case result.Hit:
					fmt.Fprintf(cmd.OutOrStdout(), "hit     %s\n", result.Technology)
				case result.Fetched:
					fmt.Fprintf(cmd.OutOrStdout(), "fetched %s (%s)\n", result.Technology, result.LibraryID)
				default:
					fmt.Fprintf(cmd.OutOrStderr(), "warning %s: %s\n", result.Technology, result.Warning)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "re-fetch even when already cached")
	cmd.Flags().StringVar(&dbPath, "db", pandorxDBPath(), "path to the SQLite database")
	return cmd
}

func syncTechnologyDocs(ctx context.Context, db *platsqlite.DB, technologies []string, force bool) ([]doccache.SyncResult, error) {
	if err := projectsqlite.SeedKnowledge(ctx, db.DB); err != nil {
		return nil, fmt.Errorf("sync-docs: seed knowledge: %w", err)
	}
	service := doccache.NewService(projectsqlite.NewDocStoreSQLite(db), projectcontext7.New())
	return service.SyncTechnologies(ctx, technologies, force)
}

func mustWd() string {
	wd, err := os.Getwd()
	if err != nil {
		return "."
	}
	return wd
}

func pandorxDBPath() string {
	return storage.KnowledgeDBPath()
}
