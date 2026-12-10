package main

import (
	"encoding/json"
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

type memorySearchOptions struct {
	workspace string
	category  string
	source    string
	limit     int
	jsonOut   bool
	dbPath    string
}

func newMemoryCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "memory",
		Short: "Inspect and search project memory and execution history",
	}

	opts := memorySearchOptions{}

	searchCmd := &cobra.Command{
		Use:   "search <query>",
		Short: "Search memories and lineages using BM25 relevance ranking",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := strings.Join(args, " ")
			workspace, err := orchdelegation.ResolveWorkspace(opts.workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}

			dbFile := opts.dbPath
			if dbFile == "" {
				dbFile, err = storage.ProjectDBPath(workspace.Dir)
				if err != nil {
					dbFile = filepath.Join(workspace.Dir, ".pandorx", "pandorx.db")
				}
			}

			if _, err := os.Stat(dbFile); os.IsNotExist(err) {
				return fmt.Errorf("database not found at %s. Has the project been initialized?", dbFile)
			}

			sink, err := orchsqlite.Open(dbFile)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer sink.Close()

			ctx := cmd.Context()

			// Search project memory through the shared FTS5 candidate path.
			projSource := projectsqlite.NewSearchSource(sink.DB())
			lineageSource := orchsqlite.NewLineageSearchSource(sink.DB())
			filter := search.Filter{
				Category: opts.category,
				Source:   opts.source,
				Limit:    opts.limit,
			}
			results, err := search.NewMemorySearchService().Search(ctx, query, filter, projSource, lineageSource)
			if err != nil {
				return fmt.Errorf("search memory: %w", err)
			}

			if opts.jsonOut {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if results == nil {
					results = []search.Result{}
				}
				// Same envelope the search_memory and search_lineage tools returned.
				return enc.Encode(struct {
					Results []search.Result `json:"results"`
					Count   int             `json:"count"`
				}{results, len(results)})
			}

			if len(results) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No matches found.")
				return nil
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Found %d match(es):\n\n", len(results))
			for i, r := range results {
				fmt.Fprintf(cmd.OutOrStdout(), "[%d] %s (%s / %s) - Score: %.2f\n", i+1, r.Document.Title, r.Document.Source, r.Document.Category, r.Score)
				fmt.Fprintf(cmd.OutOrStdout(), "    ID: %s\n", r.Document.ID)
				if r.Snippet != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "    Excerpt: %s\n", r.Snippet)
				}
				fmt.Fprintln(cmd.OutOrStdout())
			}

			return nil
		},
	}

	searchCmd.Flags().StringVar(&opts.workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	searchCmd.Flags().StringVar(&opts.category, "category", "", "Filter by category (e.g. decision, pattern, gotcha, run, step, worklog)")
	searchCmd.Flags().StringVar(&opts.source, "source", "", "Filter by source (memory, lineage)")
	searchCmd.Flags().IntVar(&opts.limit, "limit", 5, "Maximum number of results to return")
	searchCmd.Flags().BoolVar(&opts.jsonOut, "json", false, "Output results in JSON format")
	searchCmd.Flags().StringVar(&opts.dbPath, "db", "", "Path to pandorx.db")

	cmd.AddCommand(searchCmd)
	return cmd
}
