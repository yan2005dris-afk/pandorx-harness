package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	orchprocess "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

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
			job, err := repo.Get(ctx, args[0])
			if err != nil {
				return err
			}
			if job.State != string(project.DelegateJobNeedsInput) {
				return fmt.Errorf("job %s is %s; expected needs_input", job.ID, job.State)
			}
			if strings.HasPrefix(job.Question, project.ChildDelegationPrefix) {
				return fmt.Errorf("job %s requested an approved child batch; use pandorx job children", job.ID)
			}
			if len(job.Options) != 0 {
				q := sdomain.InputQuestion{Options: job.Options, MultiSelect: job.MultiSelect}
				answer, err = q.Selection(selections)
				if err != nil {
					return err
				}
			} else if len(selections) > 0 || strings.TrimSpace(answer) == "" {
				return fmt.Errorf("this question requires --answer text")
			}
			if err := repo.ResumeInputCheckpoint(ctx, job, answer); err != nil {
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
