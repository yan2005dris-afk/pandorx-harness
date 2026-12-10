package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	projectcontext7 "github.com/yan2005dris-afk/pandorx/internal/project/adapters/context7"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

type knowledgeSeederBuilder func(dbPath string) (*knowledge.Seeder, func() error, error)

var buildKnowledgeSeeder knowledgeSeederBuilder = defaultBuildKnowledgeSeeder

func defaultBuildKnowledgeSeeder(dbPath string) (*knowledge.Seeder, func() error, error) {
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeKnowledge)
	if err != nil {
		return nil, nil, fmt.Errorf("knowledge seed: open db: %w", err)
	}
	if err := projectsqlite.SeedKnowledge(context.Background(), db.DB); err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("knowledge seed: init topics: %w", err)
	}
	seeder := knowledge.NewSeeder(projectsqlite.NewDocStoreSQLite(db), projectcontext7.New())
	return seeder, db.Close, nil
}

func newKnowledgeSeedCmd() *cobra.Command {
	var topicsFlag string
	var force bool
	var jsonOut bool
	var dbPath string

	cmd := &cobra.Command{
		Use:   "seed",
		Short: "Seed the global knowledge base with curated Context7 documentation",
		Long: `seed downloads official documentation for a curated set of core
technologies from Context7 into the global knowledge SQLite database
(~/.pandorx/knowledge/pandorx.db).

Existing entries are skipped unless --force is set. Failures on individual
topics are recorded as warnings without aborting the remaining topics.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var topics []string
			if strings.TrimSpace(topicsFlag) != "" {
				for _, part := range strings.Split(topicsFlag, ",") {
					if t := strings.TrimSpace(part); t != "" {
						topics = append(topics, t)
					}
				}
			}
			return runKnowledgeSeed(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), dbPath, knowledge.SeedRequest{
				Topics: topics,
				Force:  force,
			}, jsonOut)
		},
	}

	cmd.Flags().StringVar(&topicsFlag, "topics", "", "comma-separated list of technologies to seed (defaults to curated catalog)")
	cmd.Flags().BoolVar(&force, "force", false, "re-fetch topics even if already present in the knowledge DB")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "output seed summary as JSON")
	cmd.Flags().StringVar(&dbPath, "db", pandorxDBPath(), "path to the global knowledge SQLite database")
	return cmd
}

func runKnowledgeSeed(ctx context.Context, out, errOut io.Writer, dbPath string, req knowledge.SeedRequest, jsonOut bool) error {
	seeder, closer, err := buildKnowledgeSeeder(dbPath)
	if err != nil {
		return err
	}
	if closer != nil {
		defer closer()
	}

	res, err := seeder.Seed(ctx, req)
	if err != nil {
		return err
	}

	if jsonOut {
		return json.NewEncoder(out).Encode(res)
	}

	fmt.Fprintf(out, "Seed complete: %d seeded, %d skipped, %d failed\n", len(res.Seeded), len(res.Skipped), len(res.Failed))
	if len(res.Seeded) > 0 {
		fmt.Fprintf(out, "  seeded:  %s\n", strings.Join(res.Seeded, ", "))
	}
	if len(res.Skipped) > 0 {
		fmt.Fprintf(out, "  skipped: %s\n", strings.Join(res.Skipped, ", "))
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(errOut, "warning: %s\n", w)
	}
	return nil
}
