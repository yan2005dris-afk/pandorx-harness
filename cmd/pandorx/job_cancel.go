package main

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newJobCancelCmd() *cobra.Command {
	var workspaceFlag string
	cmd := &cobra.Command{
		Use:   "cancel <job_id>",
		Short: "Cancel one queued or running delegation job",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jobID := strings.TrimSpace(args[0])
			if jobID == "" {
				return fmt.Errorf("job cancel: job id is required")
			}
			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
			if err != nil {
				return fmt.Errorf("open project database: %w", err)
			}
			defer db.Close()
			service := delegate_jobs.NewService(projectsqlite.NewDelegateJobRepositorySQLite(db.DB))
			result, err := service.RequestCancellation(cmd.Context(), jobID)
			if err != nil {
				return fmt.Errorf("cancel job %s: %w", jobID, err)
			}
			message := ""
			switch result.State {
			case project.DelegateJobCancelled:
				if result.Changed {
					message = "cancelled_before_execution"
				} else {
					message = "already_cancelled"
				}
			case project.DelegateJobCancelling:
				if result.Changed {
					message = "request_accepted"
				} else {
					message = "already_requested"
				}
				message += " process=termination_pending artifacts=may_be_partial external_rollback=not_performed"
			default:
				return fmt.Errorf("cancel job %s: unexpected state %s", jobID, result.State)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "job=%s state=%s result=%s\n", jobID, result.State, message)
			return err
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory")
	return cmd
}
