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
	var reason string
	var forceIndeterminate bool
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
			result, err := service.RequestCancellation(cmd.Context(), jobID, reason)
			if err != nil {
				if !forceIndeterminate {
					return fmt.Errorf("cancel job %s: %w", jobID, err)
				}
				// A job stuck without a matching attempt still accepts an
				// explicit indeterminate close.
				reconciled, reconcileErr := service.ReconcileCancellation(cmd.Context(), jobID, true)
				if reconcileErr != nil {
					return fmt.Errorf("cancel job %s: %w", jobID, err)
				}
				return writeCancellationResult(cmd, jobID, reconciled)
			}
			switch result.State {
			case project.DelegateJobCancelled:
				message := "already_cancelled"
				if result.Changed {
					message = "cancelled_before_execution"
				}
				return writeCancellation(cmd, jobID, result.State, message, result.CancelReason)
			case project.DelegateJobCancelling:
				// Force only applies to a job that was already cancelling: a
				// fresh request must first give the worker its chance to stop
				// the managed process.
				reconciled, err := service.ReconcileCancellation(cmd.Context(), jobID, forceIndeterminate && !result.Changed)
				if err != nil {
					return fmt.Errorf("cancel job %s: reconcile: %w", jobID, err)
				}
				if reconciled.State != project.DelegateJobCancelling {
					return writeCancellationResult(cmd, jobID, reconciled)
				}
				message := "request_accepted"
				if !result.Changed {
					message = "already_requested"
				}
				message += " process=termination_pending artifacts=may_be_partial external_rollback=not_performed"
				if forceIndeterminate && result.Changed {
					message += " hint=rerun_with_--force-indeterminate_if_the_worker_does_not_confirm"
				} else if !forceIndeterminate {
					message += " hint=--force-indeterminate_only_if_the_process_is_known_stopped"
				}
				return writeCancellation(cmd, jobID, result.State, message, result.CancelReason)
			default:
				return fmt.Errorf("cancel job %s: unexpected state %s", jobID, result.State)
			}
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory")
	cmd.Flags().StringVar(&reason, "reason", "", "optional motive for the cancellation (sanitized and stored on the job)")
	cmd.Flags().BoolVar(&forceIndeterminate, "force-indeterminate", false, "close a stuck cancelling job as failed/cancellation_indeterminate")
	return cmd
}

func writeCancellation(cmd *cobra.Command, jobID string, state project.DelegateJobState, message, reason string) error {
	if reason != "" {
		message += fmt.Sprintf(" reason=%q", reason)
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "job=%s state=%s result=%s\n", jobID, state, message)
	return err
}

// writeCancellationResult reports a reconciliation without promising a stop.
func writeCancellationResult(cmd *cobra.Command, jobID string, result delegate_jobs.CancellationReconciliation) error {
	message := ""
	switch result.State {
	case project.DelegateJobCancelled:
		message = "already_cancelled"
		if result.Changed {
			message = "cancelled_from_attempt_evidence"
		}
	case project.DelegateJobFailed:
		message = "already_cancellation_indeterminate"
		if result.Changed {
			message = "cancellation_indeterminate process=unconfirmed artifacts=may_be_partial external_rollback=not_performed"
		}
	default:
		message = "termination_pending process=unconfirmed"
	}
	if result.AttemptState != "" {
		message += " attempt=" + string(result.AttemptState)
	}
	return writeCancellation(cmd, jobID, result.State, message, result.CancelReason)
}
