package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	orchprocess "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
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
			if err := resumeJobInputCheckpoint(ctx, repo, args[0], answer, selections); err != nil {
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

func resumeJobInputCheckpoint(ctx context.Context, repo *projectsqlite.DelegateJobRepositorySQLite, jobID, answer string, selections []string) error {
	if strings.TrimSpace(answer) != "" && len(selections) > 0 {
		return jobAnswerFailure{message: "answer and selections are mutually exclusive", kind: errJobAnswerInvalid}
	}
	job, err := repo.Get(ctx, jobID)
	if err != nil {
		return err
	}
	if job.State != string(project.DelegateJobNeedsInput) {
		return jobAnswerFailure{message: fmt.Sprintf("job %s is %s; expected needs_input", job.ID, job.State), kind: errJobAnswerNotRespondable}
	}
	if strings.HasPrefix(job.Question, project.ChildDelegationPrefix) {
		return jobAnswerFailure{message: fmt.Sprintf("job %s requested an approved child batch; use pandorx job children", job.ID), kind: errJobAnswerNotRespondable}
	}
	if len(job.Options) != 0 {
		answer, err = (sdomain.InputQuestion{Options: job.Options, MultiSelect: job.MultiSelect}).Selection(selections)
		if err != nil {
			return jobAnswerFailure{message: err.Error(), kind: errJobAnswerInvalid}
		}
	} else if len(selections) > 0 || strings.TrimSpace(answer) == "" {
		return jobAnswerFailure{message: "this question requires --answer text", kind: errJobAnswerInvalid}
	}
	return repo.ResumeInputCheckpoint(ctx, job, answer)
}
