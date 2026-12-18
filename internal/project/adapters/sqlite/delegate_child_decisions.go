package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var _ delegate_jobs.ChildBatchRepository = (*DelegateJobRepositorySQLite)(nil)

// DecideChildBatch seals one decision for the parent's current paused proposal
// with the typed mode of the question its CAS is bound to.
func (r *DelegateJobRepositorySQLite) DecideChildBatch(ctx context.Context, parent *project.DelegateJob, batch, decision string) error {
	proposal, _, err := parent.ChildProposal()
	if err != nil {
		return err
	}
	mode := project.ChildBatchMode(proposal.Mode)
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO delegation_child_decisions(batch_id, parent_job_id, parent_step_id, decision, mode, decided_at)
		SELECT ?, id, step_id, ?, ?, ? FROM delegation_jobs
		WHERE id = ? AND step_id = ? AND question = ? AND state = 'needs_input'
		ON CONFLICT DO NOTHING`, batch, decision, string(mode), time.Now().UTC(), parent.ID, parent.StepID, parent.Question)
	if err != nil {
		return err
	}
	var existingDecision, existingMode string
	err = r.db.QueryRowContext(ctx, "SELECT decision, mode FROM delegation_child_decisions WHERE batch_id = ?", batch).Scan(&existingDecision, &existingMode)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("parent proposal changed before the decision was recorded")
	}
	if err != nil {
		return err
	}
	if existingDecision != decision || existingMode != string(mode) {
		return fmt.Errorf("child proposal already has a %s/%s decision", existingDecision, existingMode)
	}
	return nil
}

// childBatchWriter is the statement surface shared by *sql.DB and *sql.Conn,
// so the seal CAS runs either standalone or inside an immediate transaction.
type childBatchWriter interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// SealChildBatch stores a decided batch's bounded results and returns the
// canonical payload. The UPDATE is the compare-and-set: a later writer either
// matches the seal or fails.
func (r *DelegateJobRepositorySQLite) SealChildBatch(ctx context.Context, batch string, results project.ChildBatchResults) (string, error) {
	return sealChildBatch(ctx, r.db, batch, results)
}

// sealChildBatch is the CAS shared by the standalone seal and the cascade
// seal, which runs it while holding SQLite's write lock.
func sealChildBatch(ctx context.Context, q childBatchWriter, batch string, results project.ChildBatchResults) (string, error) {
	payload, err := results.Marshal()
	if err != nil {
		return "", err
	}
	result, err := q.ExecContext(ctx, `
		UPDATE delegation_child_decisions SET results_json = ?
		WHERE batch_id = ? AND results_json IS NULL`, string(payload), batch)
	if err != nil {
		return "", fmt.Errorf("delegate_jobs: seal child batch: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if affected == 1 {
		return string(payload), nil
	}
	var stored sql.NullString
	if err := q.QueryRowContext(ctx, "SELECT results_json FROM delegation_child_decisions WHERE batch_id = ?", batch).Scan(&stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", delegate_jobs.ErrChildBatchNotFound
		}
		return "", fmt.Errorf("delegate_jobs: read child batch seal: %w", err)
	}
	if !stored.Valid {
		return "", fmt.Errorf("delegate_jobs: child batch %q could not be sealed", batch)
	}
	if stored.String != string(payload) {
		return "", fmt.Errorf("%w: %s", delegate_jobs.ErrChildBatchSealed, batch)
	}
	return stored.String, nil
}

// GetChildBatch reads the decision, mode and sealed results of one batch.
func (r *DelegateJobRepositorySQLite) GetChildBatch(ctx context.Context, batch string) (project.ChildBatch, error) {
	var ledger project.ChildBatch
	var mode string
	var results sql.NullString
	err := r.db.QueryRowContext(ctx, `
		SELECT batch_id, parent_job_id, decision, mode, results_json
		FROM delegation_child_decisions WHERE batch_id = ?`, batch).Scan(
		&ledger.BatchID, &ledger.ParentJobID, &ledger.Decision, &mode, &results)
	if errors.Is(err, sql.ErrNoRows) {
		return project.ChildBatch{}, delegate_jobs.ErrChildBatchNotFound
	}
	if err != nil {
		return project.ChildBatch{}, fmt.Errorf("delegate_jobs: get child batch: %w", err)
	}
	ledger.Mode = project.ChildBatchMode(mode)
	if results.Valid {
		sealed, err := project.UnmarshalChildBatchResults([]byte(results.String))
		if err != nil {
			return project.ChildBatch{}, fmt.Errorf("delegate_jobs: decode child batch results: %w", err)
		}
		ledger.Results = &sealed
	}
	return ledger, nil
}

// ResumeChildCheckpoint delivers a child-batch outcome only to the paused
// proposal it belongs to. It keeps the child_checkpoint actor and ledger; a
// human answer goes through AnswerInputCheckpoint instead.
func (r *DelegateJobRepositorySQLite) ResumeChildCheckpoint(ctx context.Context, parent *project.DelegateJob, answer string) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobNeedsInput, project.DelegateJobQueued, project.DelegateJobActorChildCheckpoint); err != nil {
		return fmt.Errorf("delegate_jobs: resume child checkpoint transition: %w", err)
	}
	err := r.mutateWithEvent(ctx, parent.ID, string(project.DelegateJobNeedsInput), project.JobEventActorChildCheckpoint, project.JobEventCauseChildCheckpoint, fmt.Errorf("parent proposal is no longer awaiting input"), `
		UPDATE delegation_jobs SET state = 'queued', user_answer = ?, queued_at = ?, claimed_by = NULL, lease_expires_at = NULL
		WHERE id = ? AND step_id = ? AND question = ? AND state = 'needs_input'`, answer, time.Now().UTC(), parent.ID, parent.StepID, parent.Question)
	return err
}

func (r *DelegateJobRepositorySQLite) CheckChildBatchDecision(ctx context.Context, batch, decision string) error {
	var stored string
	err := r.db.QueryRowContext(ctx, "SELECT decision FROM delegation_child_decisions WHERE batch_id = ?", batch).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && stored != decision) {
		return fmt.Errorf("child batch %q has no %s decision", batch, decision)
	}
	return err
}
