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
	var workspaceFlag, reason, groupID string
	var forceIndeterminate, cascade bool
	cmd := &cobra.Command{
		Use:   "cancel [job_id] [--group <group-id>] [--cascade]",
		Short: "Cancel one delegation job, its descendant tree, or every cancelable member of a group",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			jobID := ""
			if len(args) == 1 {
				jobID = strings.TrimSpace(args[0])
			}
			groupID = strings.TrimSpace(groupID)
			if (jobID == "") == (groupID == "") {
				return fmt.Errorf("job cancel: provide exactly one of a job id or --group")
			}
			if cascade && groupID != "" {
				return fmt.Errorf("job cancel: --cascade cannot be combined with --group")
			}
			if cascade && forceIndeterminate {
				return fmt.Errorf("job cancel: --cascade cannot be combined with --force-indeterminate")
			}
			if groupID != "" {
				if forceIndeterminate {
					return fmt.Errorf("job cancel: --force-indeterminate cannot be combined with --group")
				}
				// Cancelling a whole group has a wider blast radius than one
				// Job: it keeps the same guard as `job children` (D9).
				if err := requireParentOrchestrator("job cancel --group"); err != nil {
					return err
				}
			}
			if cascade {
				// A cascade reaches every dispatched descendant, so it keeps
				// the same authorization guard as group cancellation (D9).
				if err := requireParentOrchestrator("job cancel --cascade"); err != nil {
					return err
				}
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
			if groupID != "" {
				group, err := service.RequestGroupCancellation(cmd.Context(), groupID, reason)
				if err != nil {
					return fmt.Errorf("cancel group %s: %w", groupID, err)
				}
				return writeGroupCancellation(cmd, group)
			}
			if cascade {
				result, err := service.RequestCascadeCancellation(cmd.Context(), jobID, reason)
				if err != nil {
					return fmt.Errorf("cancel job %s: %w", jobID, err)
				}
				return writeCascadeCancellation(cmd, result)
			}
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
	cmd.Flags().StringVar(&groupID, "group", "", "cancel every cancelable member of this group instead of one job")
	cmd.Flags().BoolVar(&cascade, "cascade", false, "also cancel every dispatched descendant of the job, target first")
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

// writeGroupCancellation reports the aggregate and one line per member. A
// member moved to cancelling only had its stop requested, never confirmed.
func writeGroupCancellation(cmd *cobra.Command, result delegate_jobs.GroupCancellation) error {
	out := cmd.OutOrStdout()
	if _, err := fmt.Fprintf(out, "group=%s members=%d changed=%d\n", result.GroupID, len(result.Members), result.Changed); err != nil {
		return err
	}
	for _, member := range result.Members {
		line := fmt.Sprintf("job=%s state=%s result=%s", member.JobID, member.State, member.Outcome)
		if member.CancelReason != "" {
			line += fmt.Sprintf(" reason=%q", member.CancelReason)
		}
		switch member.Outcome {
		case delegate_jobs.GroupMemberCancelling, delegate_jobs.GroupMemberAlreadyCancelling:
			line += " process=termination_pending artifacts=may_be_partial external_rollback=not_performed"
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
}

// writeCascadeCancellation reports the aggregate and one line per visited Job,
// target first, then the ledger seals of the batches the cascade closed. A
// member moved to cancelling only had its stop requested.
func writeCascadeCancellation(cmd *cobra.Command, result delegate_jobs.CascadeCancellation) error {
	out := cmd.OutOrStdout()
	if _, err := fmt.Fprintf(out, "job=%s cascade members=%d changed=%d\n", result.RootID, len(result.Members), result.Changed); err != nil {
		return err
	}
	for _, member := range result.Members {
		line := fmt.Sprintf("job=%s depth=%d state=%s result=%s", member.JobID, member.Depth, member.State, member.Outcome)
		if member.CancelReason != "" {
			line += fmt.Sprintf(" reason=%q", member.CancelReason)
		}
		switch member.Outcome {
		case delegate_jobs.GroupMemberCancelling, delegate_jobs.GroupMemberAlreadyCancelling:
			line += " process=termination_pending artifacts=may_be_partial external_rollback=not_performed"
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	for _, batch := range result.Batches {
		line := fmt.Sprintf("batch=%s mode=%s sealed=%t", batch.BatchID, batch.Mode, batch.Sealed)
		if batch.Sealed {
			line += fmt.Sprintf(" outcome=%s units=%d", batch.Outcome, batch.Units)
			if batch.Outcome == project.ChildBatchOutcomeHostOwned {
				line += " host_owned=true process=not_controlled"
			}
		}
		if len(batch.Pending) > 0 {
			line += " pending=" + strings.Join(batch.Pending, ",")
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	return nil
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
