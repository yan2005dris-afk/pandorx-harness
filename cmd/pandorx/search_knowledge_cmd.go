package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/community"
	projectcontext7 "github.com/yan2005dris-afk/pandorx/internal/project/adapters/context7"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// tieredBuilder builds the three-level cascade for a database path and
// returns it with a closer. Tests swap it for a local-only cascade.
type tieredBuilder func(dbPath string) (*doccache.TieredService, knowledge.FreeSearcher, func() error, error)

// buildTieredServices is the production builder; replaced in tests.
var buildTieredServices tieredBuilder = defaultBuildTieredServices

// defaultBuildTieredServices wires the cascade against .pandorx.db and the
// real external providers.
func defaultBuildTieredServices(dbPath string) (*doccache.TieredService, knowledge.FreeSearcher, func() error, error) {
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeKnowledge)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("search-knowledge: open db: %w", err)
	}
	docs := doccache.NewService(projectsqlite.NewDocStoreSQLite(db), projectcontext7.New())
	tiered := doccache.NewTieredService(
		docs,
		projectsqlite.NewCommunityStoreSQLite(db),
		community.New(),
	)
	return tiered, projectsqlite.NewKnowledgeStoreSQLite(db, nil), db.Close, nil
}

// newSearchKnowledgeCmd returns `pandorx search-knowledge "<query>"` (S4):
// one question, answered by the cascade, always showing which level spoke.
func newSearchKnowledgeCmd() *cobra.Command {
	var forceWeb, jsonOut bool
	var dbPath string
	cmd := &cobra.Command{
		Use:   `search-knowledge "<query>"`,
		Short: "Answer a question from local knowledge, official docs and the community",
		Long: `search-knowledge answers a question with the three-level cascade:

  1. LOCAL CACHE  cached gotchas and official docs (~/.pandorx/knowledge/knowledge.db)
  2. CONTEXT7     official documentation, fetched on miss and cached
  3. COMMUNITY    StackOverflow/Reddit, synthesized and cached as a gotcha

Every external answer is written back to the local cache: the first query
pays the network, every later query is answered offline. The answer starts
with the level that produced it, e.g. [LOCAL CACHE] or [COMMUNITY: Reddit].

With --force-web the local levels are skipped and the web is consulted again.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSearchKnowledge(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), dbPath, args[0], forceWeb, jsonOut)
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "include cascade and full-text matches in JSON")
	cmd.Flags().BoolVar(&forceWeb, "force-web", false, "skip the local cache and search the web again")
	cmd.Flags().StringVar(&dbPath, "db", pandorxDBPath(), "path to the global knowledge SQLite database")
	return cmd
}

// runSearchKnowledge executes the cascade and prints the sourced answer:
// the level label first, the knowledge block next, warnings on stderr.
func runSearchKnowledge(ctx context.Context, out, errOut io.Writer, dbPath, query string, forceWeb, jsonOut bool) error {
	tiered, searcher, closer, err := buildTieredServices(dbPath)
	if err != nil {
		return err
	}
	if closer != nil {
		defer closer()
	}

	result := tiered.Retrieve(ctx, query, forceWeb)
	if jsonOut {
		return json.NewEncoder(out).Encode(knowledge.CombineSearch(ctx, query, result, searcher))
	}
	fmt.Fprintf(out, "[%s]\n", result.Source)
	if content := strings.TrimSpace(result.Content); content != "" {
		fmt.Fprintln(out, content)
	} else if result.Source == doccache.SourceNone {
		fmt.Fprintln(out, "no knowledge found for this query")
	}
	if result.Warning != "" {
		fmt.Fprintf(errOut, "warning: %s\n", result.Warning)
	}
	return nil
}
