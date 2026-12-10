package main

import (
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/search/pddsearch"
)

// newSearchTasksCmd returns `pandorx search tasks [query] [--status=pending|completed|all] [--feature=<slug>]` (S2):
func newSearchTasksCmd() *cobra.Command {
	var jsonOut bool
	var workspace string
	var status string
	var feature string
	cmd := &cobra.Command{
		Use:   "tasks [query]",
		Short: "Search tasks in PDD files",
		Long: `Search task checkboxes in PDD specifications and Kanban cards.

Filters:
  --status: filter by pending, completed, or all (default: all)
  --feature: filter by feature slug`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) > 0 {
				query = args[0]
			}

			ws, err := orchdelegation.ResolveWorkspace(workspace, os.Getenv(orchdelegation.WorkspaceEnvVar))
			if err != nil {
				return err
			}
			opts := pddsearch.SearchTaskOptions{Workspace: ws.Dir,
				Query:   query,
				Status:  status,
				Feature: feature,
			}

			tasks, err := pddsearch.SearchTasks(opts)
			if err != nil {
				return fmt.Errorf("search tasks: %w", err)
			}
			if jsonOut {
				if tasks == nil {
					tasks = []pddsearch.TaskItem{}
				}
				// Same envelope the search_tasks MCP tool returned.
				return writeJSON(cmd, map[string]any{"tasks": tasks, "results": tasks, "count": len(tasks)})
			}

			if len(tasks) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no tasks found")
				return nil
			}

			fmt.Fprintln(cmd.OutOrStdout(), "Found tasks:")
			for _, t := range tasks {
				statusMarker := " "
				if t.Status == "completed" {
					statusMarker = "x"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "  [%s] %s %s (%s)\n",
					statusMarker, t.ID, t.Title, t.Feature)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "emit {tasks, results, count} as JSON")
	cmd.Flags().StringVar(&status, "status", "all", "filter tasks by status: pending, completed, or all")
	cmd.Flags().StringVar(&feature, "feature", "", "filter tasks by feature slug")
	return cmd
}

// newSearchSpecsCmd returns `pandorx search specs [query]` (S2):
func newSearchSpecsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "specs [query]",
		Short: "Search specs (S1..Sn) in PDD files",
		Long: `Search specs (S1..Sn) in pdd/tasks/*.md files.

Query: optional search term to filter specs by title or spec reference.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			query := ""
			if len(args) > 0 {
				query = args[0]
			}

			opts := pddsearch.SearchSpecOptions{
				Query:   query,
				Feature: "",
			}

			specs, err := pddsearch.SearchSpecs(opts)
			if err != nil {
				return fmt.Errorf("search specs: %w", err)
			}

			if len(specs) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no specs found")
				return nil
			}

			fmt.Fprintln(cmd.OutOrStdout(), "Found specs:")
			for _, s := range specs {
				fmt.Fprintf(cmd.OutOrStdout(), "  %s: %s (%s)\n", s.SpecRef, s.Title, s.Feature)
			}
			return nil
		},
	}
	return cmd
}

// newSearchCmd returns `pandorx search` command suite (S2):
func newSearchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search",
		Short: "Search PDD tasks, specs, decisions, and knowledge",
		Long: `Search the pandorx PDD knowledge base.

Subcommands:
  tasks    Search tasks with filters for status and feature
  specs    Search specs (S1..N) by optional query`,
	}

	cmd.AddCommand(newSearchTasksCmd())
	cmd.AddCommand(newSearchSpecsCmd())

	return cmd
}
