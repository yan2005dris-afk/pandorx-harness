package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newJobTreeCmd() *cobra.Command {
	var workspaceFlag string
	var jsonOutput bool
	cmd := &cobra.Command{
		Use:   "tree <job-id>",
		Short: "Show the delegation tree rooted at a job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer func() { _ = db.Close() }()
			tree, err := projectsqlite.NewDelegateJobRepositorySQLite(db.DB).Descendants(cmd.Context(), args[0])
			if errors.Is(err, delegate_jobs.ErrNotFound) {
				return fmt.Errorf("job %q not found", args[0])
			}
			if err != nil {
				return err
			}
			if jsonOutput {
				return writeJSON(cmd, tree)
			}
			return writeDelegationTree(cmd, tree)
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit the tree as JSON")
	return cmd
}

// writeDelegationTree renders the flat depth-ordered tree: a Job line, then the
// batches it decided and their native units. External units are the Job lines.
func writeDelegationTree(cmd *cobra.Command, tree delegate_jobs.DelegationTree) error {
	out := cmd.OutOrStdout()
	batches := make(map[string][]delegate_jobs.DelegationTreeBatch)
	for _, batch := range tree.Batches {
		batches[batch.ParentJobID] = append(batches[batch.ParentJobID], batch)
	}
	for _, node := range tree.Nodes {
		indent := strings.Repeat("  ", node.Depth)
		line := fmt.Sprintf("%sjob %s depth=%d state=%s role=%s", indent, node.JobID, node.Depth, node.State, node.Role)
		if node.Ticket != "" {
			line += " ticket=" + node.Ticket
		}
		if node.BatchID != "" {
			line += " batch=" + node.BatchID
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
		for _, batch := range batches[node.JobID] {
			seal := "open"
			if batch.Mode == project.ChildBatchModeNative && !batch.Sealed {
				seal = "open host_owned"
			}
			if batch.Sealed {
				seal = string(batch.Outcome)
			}
			if _, err := fmt.Fprintf(out, "%s  batch %s mode=%s decision=%s sealed=%s\n", indent, batch.BatchID, batch.Mode, batch.Decision, seal); err != nil {
				return err
			}
			for _, unit := range batch.Units {
				if _, err := fmt.Fprintf(out, "%s    unit %s role=%s mode=%s state=%s agent=%s\n", indent, unit.Ticket, unit.Role, unit.Mode, unit.State, unit.AgentID); err != nil {
					return err
				}
			}
		}
	}
	if tree.Truncated {
		_, err := fmt.Fprintln(out, "truncated=true (cycle cut)")
		return err
	}
	return nil
}
