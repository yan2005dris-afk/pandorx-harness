package main

import (
	"context"
	"errors"
	"strings"

	"github.com/spf13/cobra"
	orchprocess "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

var (
	errJobAnswerNotRespondable = errors.New("job checkpoint is not respondable")
	errJobAnswerInvalid        = errors.New("invalid checkpoint answer")
)

type jobAnswerFailure struct {
	message string
	kind    error
}

func (e jobAnswerFailure) Error() string { return e.message }
func (e jobAnswerFailure) Unwrap() error { return e.kind }

func newJobAnswerCmd() *cobra.Command {
	var workspaceFlag, answer string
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
			db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
			if err != nil {
				return err
			}
			defer db.Close()
			repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
			if err := resumeJobInputCheckpoint(ctx, repo, args[0], answer, selections, project.AnswerSurfaceCLI); err != nil {
				return err
			}
			_, err = orchprocess.NewWorkerSpawnerExec(workspace, dbPath).EnsureRunner(ctx, 1)
			return err
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory")
	cmd.Flags().StringVar(&answer, "answer", "", "human answer for an open question")
	cmd.Flags().StringArrayVar(&selections, "select", nil, "human choice (repeatable for multi-select questions)")
	cmd.MarkFlagsMutuallyExclusive("answer", "select")
	return cmd
}

func resumeJobInputCheckpoint(ctx context.Context, repo *projectsqlite.DelegateJobRepositorySQLite, jobID, answer string, selections []string, surface project.AnswerSurface) error {
	if strings.TrimSpace(answer) != "" && len(selections) > 0 {
		return jobAnswerFailure{message: "answer and selections are mutually exclusive", kind: errJobAnswerInvalid}
	}
	err := delegate_jobs.AnswerCheckpoint(ctx, repo, delegate_jobs.AnswerInput{
		JobID: jobID, Answer: answer, Selections: selections, Surface: surface,
	}, delegate_jobs.OSAccount())
	switch {
	case err == nil:
		return nil
	case errors.Is(err, delegate_jobs.ErrInvalidCheckpointAnswer):
		return jobAnswerFailure{message: err.Error(), kind: errJobAnswerInvalid}
	case errors.Is(err, delegate_jobs.ErrCheckpointObsolete), errors.Is(err, delegate_jobs.ErrCheckpointChildBatch):
		return jobAnswerFailure{message: err.Error(), kind: errJobAnswerNotRespondable}
	default:
		return err
	}
}
