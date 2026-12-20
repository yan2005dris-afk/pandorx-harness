package main

import (
	"errors"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/ipc"
	orchprocess "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

func newJobAnswerCmd() *cobra.Command {
	var workspaceFlag, answer, commandID string
	var selections []string
	cmd := &cobra.Command{
		Use:   "answer <job-id>",
		Short: "Return a human answer to a paused job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireParentOrchestrator("job answer"); err != nil {
				return err
			}
			ctx := cmd.Context()
			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			dbPath := workerDBPath(workspace)
			db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
			if err != nil {
				return err
			}
			defer db.Close()
			repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
			err = ipc.ResumeJobInputCheckpoint(ctx, repo, args[0], answer, selections, commandID, project.AnswerSurfaceCLI)
			if err != nil && !errors.Is(err, delegate_jobs.ErrAlreadyAnswered) {
				return err
			}
			_, err = orchprocess.NewWorkerSpawnerExec(workspace, dbPath).EnsureRunner(ctx, 1)
			return err
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory")
	cmd.Flags().StringVar(&answer, "answer", "", "human answer for an open question")
	cmd.Flags().StringArrayVar(&selections, "select", nil, "human choice (repeatable for multi-select questions)")
	cmd.Flags().StringVar(&commandID, "command-id", "", "idempotency key for this answer (defaults to the checkpoint and answer digest)")
	cmd.MarkFlagsMutuallyExclusive("answer", "select")
	return cmd
}
