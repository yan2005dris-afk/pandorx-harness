package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// DecideChildBatch seals one decision for the parent's current paused proposal.
func (r *DelegateJobRepositorySQLite) DecideChildBatch(ctx context.Context, parent *project.DelegateJob, batch, decision string) error {
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO delegation_child_decisions(batch_id, parent_job_id, parent_step_id, decision, decided_at)
		SELECT ?, id, step_id, ?, ? FROM delegation_jobs
		WHERE id = ? AND step_id = ? AND question = ? AND state = 'needs_input'
		ON CONFLICT DO NOTHING`, batch, decision, time.Now().UTC(), parent.ID, parent.StepID, parent.Question)
	if err != nil {
		return err
	}
	var existing string
	err = r.db.QueryRowContext(ctx, "SELECT decision FROM delegation_child_decisions WHERE batch_id = ?", batch).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("parent proposal changed before the decision was recorded")
	}
	if err != nil {
		return err
	}
	if existing != decision {
		return fmt.Errorf("child proposal already has a %s decision", existing)
	}
	return nil
}

// ResumeInputCheckpoint delivers the outcome only to the paused checkpoint it belongs to.
func (r *DelegateJobRepositorySQLite) ResumeInputCheckpoint(ctx context.Context, parent *project.DelegateJob, answer string) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobNeedsInput, project.DelegateJobQueued, project.DelegateJobActorChildCheckpoint); err != nil {
		return fmt.Errorf("delegate_jobs: resume input checkpoint transition: %w", err)
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE delegation_jobs SET state = 'queued', user_answer = ?, queued_at = ?, claimed_by = NULL, lease_expires_at = NULL
		WHERE id = ? AND step_id = ? AND question = ? AND state = 'needs_input'`, answer, time.Now().UTC(), parent.ID, parent.StepID, parent.Question)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("parent proposal is no longer awaiting input")
	}
	return nil
}

func (r *DelegateJobRepositorySQLite) CheckChildBatchDecision(ctx context.Context, batch, decision string) error {
	var stored string
	err := r.db.QueryRowContext(ctx, "SELECT decision FROM delegation_child_decisions WHERE batch_id = ?", batch).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && stored != decision) {
		return fmt.Errorf("child batch %q has no %s decision", batch, decision)
	}
	return err
}
