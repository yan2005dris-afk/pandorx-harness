package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// ExecutionRunRepositorySQLite persists ExecutionRun rows with idempotent
// creation and generation-fenced CAS transitions (ADR 0040 D4/D5).
type ExecutionRunRepositorySQLite struct {
	db *sql.DB
}

// NewExecutionRunRepositorySQLite creates a SQLite-backed run repository.
func NewExecutionRunRepositorySQLite(db *sql.DB) *ExecutionRunRepositorySQLite {
	return &ExecutionRunRepositorySQLite{db: db}
}

var _ delegate_jobs.RunRepository = (*ExecutionRunRepositorySQLite)(nil)

// executionRunColumns is the explicit read/write surface. payload is left to
// its default so later units can extend the row without DDL.
const executionRunColumns = `id, task_slug, task_representation, task_revision, task_status, plan_hash,
	authorization_basis, approval_id, authorization_scope, authorization_source, authorization_reason,
	job_id, attempt_id, lineage_id, step_id, idempotency_key, request_hash, state, generation, created_at, updated_at`

func scanExecutionRun(row interface{ Scan(dest ...any) error }) (project.ExecutionRun, error) {
	var (
		run            project.ExecutionRun
		representation string
		basis          string
		state          string
	)
	err := row.Scan(&run.ID, &run.Task.Slug, &representation, &run.Task.Revision, &run.Task.Status, &run.Task.PlanHash,
		&basis, &run.Authorization.ApprovalID, &run.Authorization.Scope, &run.Authorization.Source, &run.Authorization.Reason,
		&run.References.JobID, &run.References.AttemptID, &run.References.LineageID, &run.References.StepID,
		&run.IdempotencyKey, &run.RequestHash, &state, &run.Generation, &run.CreatedAt, &run.UpdatedAt)
	if err != nil {
		return project.ExecutionRun{}, err
	}
	run.Task.Representation = project.TaskRepresentation(representation)
	run.Authorization.Basis = project.AuthorizationBasis(basis)
	run.State = project.RunState(state)
	return run, nil
}

func (r *ExecutionRunRepositorySQLite) getBy(ctx context.Context, where string, args ...any) (project.ExecutionRun, error) {
	run, err := scanExecutionRun(r.db.QueryRowContext(ctx,
		`SELECT `+executionRunColumns+` FROM execution_runs WHERE `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return project.ExecutionRun{}, delegate_jobs.ErrRunNotFound
	}
	if err != nil {
		return project.ExecutionRun{}, fmt.Errorf("execution runs: read row: %w", err)
	}
	return run, nil
}

// Get returns the run by id, or ErrRunNotFound.
func (r *ExecutionRunRepositorySQLite) Get(ctx context.Context, id string) (project.ExecutionRun, error) {
	return r.getBy(ctx, "id = ?", id)
}

// GetByApproval returns the run that consumed the approval, or ErrRunNotFound.
func (r *ExecutionRunRepositorySQLite) GetByApproval(ctx context.Context, approvalID string) (project.ExecutionRun, error) {
	if strings.TrimSpace(approvalID) == "" {
		return project.ExecutionRun{}, delegate_jobs.ErrRunNotFound
	}
	return r.getBy(ctx, "approval_id = ?", approvalID)
}

// ListByTask returns the runs of a task, newest first.
func (r *ExecutionRunRepositorySQLite) ListByTask(ctx context.Context, taskSlug string) ([]project.ExecutionRun, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+executionRunColumns+` FROM execution_runs WHERE task_slug = ? ORDER BY created_at DESC, id DESC`, taskSlug)
	if err != nil {
		return nil, fmt.Errorf("execution runs: list by task: %w", err)
	}
	defer rows.Close()
	out := []project.ExecutionRun{}
	for rows.Next() {
		run, err := scanExecutionRun(rows)
		if err != nil {
			return nil, fmt.Errorf("execution runs: scan row: %w", err)
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// ListAll returns every run, newest first.
func (r *ExecutionRunRepositorySQLite) ListAll(ctx context.Context) ([]project.ExecutionRun, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+executionRunColumns+` FROM execution_runs ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, fmt.Errorf("execution runs: list all: %w", err)
	}
	defer rows.Close()
	out := []project.ExecutionRun{}
	for rows.Next() {
		run, err := scanExecutionRun(rows)
		if err != nil {
			return nil, fmt.Errorf("execution runs: scan row: %w", err)
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// Create inserts the run once and returns the stored row.
func (r *ExecutionRunRepositorySQLite) Create(ctx context.Context, run *project.ExecutionRun) (project.ExecutionRun, bool, error) {
	if run == nil {
		return project.ExecutionRun{}, false, fmt.Errorf("execution runs: run is nil")
	}
	now := time.Now().UTC()
	if run.ID == "" {
		id, err := project.NewRunID()
		if err != nil {
			return project.ExecutionRun{}, false, fmt.Errorf("execution runs: generate id: %w", err)
		}
		run.ID = id
	}
	run.IdempotencyKey = strings.TrimSpace(run.IdempotencyKey)
	if run.State == "" {
		run.State = project.RunStateAuthorized
	}
	// The caller describes the frozen request; the domain derives its hash so
	// two equivalent authorizations cannot disagree by hand (ADR 0040 D4).
	if strings.TrimSpace(run.RequestHash) == "" {
		requestHash, err := run.CanonicalRequestHash()
		if err != nil {
			return project.ExecutionRun{}, false, err
		}
		run.RequestHash = requestHash
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	if run.UpdatedAt.IsZero() {
		run.UpdatedAt = run.CreatedAt
	}
	if err := run.Validate(); err != nil {
		return project.ExecutionRun{}, false, err
	}
	res, err := r.db.ExecContext(ctx, `INSERT INTO execution_runs (`+executionRunColumns+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING`,
		run.ID, run.Task.Slug, string(run.Task.Representation), run.Task.Revision, run.Task.Status, run.Task.PlanHash,
		string(run.Authorization.Basis), run.Authorization.ApprovalID, run.Authorization.Scope, run.Authorization.Source, run.Authorization.Reason,
		run.References.JobID, run.References.AttemptID, run.References.LineageID, run.References.StepID,
		run.IdempotencyKey, run.RequestHash, string(run.State), run.Generation, run.CreatedAt, run.UpdatedAt)
	if err != nil {
		return project.ExecutionRun{}, false, fmt.Errorf("execution runs: insert: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return project.ExecutionRun{}, false, err
	}
	if affected == 1 {
		return *run, true, nil
	}
	// The insert was ignored: name the row that owns the key or the approval
	// instead of returning a silent duplicate.
	stored, err := r.getBy(ctx, "idempotency_key = ?", run.IdempotencyKey)
	switch {
	case err == nil && stored.RequestHash != run.RequestHash:
		return stored, false, fmt.Errorf("%w: key %q belongs to run %s", delegate_jobs.ErrRunIdempotencyConflict, run.IdempotencyKey, stored.ID)
	case err == nil:
		return stored, false, nil
	case !errors.Is(err, delegate_jobs.ErrRunNotFound):
		return project.ExecutionRun{}, false, err
	}
	if run.Authorization.ApprovalID != "" {
		stored, err := r.getBy(ctx, "approval_id = ?", run.Authorization.ApprovalID)
		switch {
		case err == nil:
			return stored, false, fmt.Errorf("%w: approval %s belongs to run %s", delegate_jobs.ErrRunApprovalConflict, run.Authorization.ApprovalID, stored.ID)
		case !errors.Is(err, delegate_jobs.ErrRunNotFound):
			return project.ExecutionRun{}, false, err
		}
	}
	return project.ExecutionRun{}, false, fmt.Errorf("execution runs: insert %s was ignored without an observable conflict", run.ID)
}

func (r *ExecutionRunRepositorySQLite) casUpdate(ctx context.Context, id, query string, args ...any) (project.ExecutionRun, error) {
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return project.ExecutionRun{}, fmt.Errorf("execution runs: update %s: %w", id, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return project.ExecutionRun{}, err
	}
	current, err := r.Get(ctx, id)
	if err != nil {
		return project.ExecutionRun{}, err
	}
	if affected == 1 {
		return current, nil
	}
	return current, fmt.Errorf("%w: run %s is %s at generation %d", delegate_jobs.ErrRunGenerationConflict, id, current.State, current.Generation)
}

// Transition applies a CAS on (state, generation) and increments generation.
// A request whose target equals the expected state only verifies generation.
func (r *ExecutionRunRepositorySQLite) Transition(ctx context.Context, id string, from project.RunState, generation int64, to project.RunState, at time.Time) (project.ExecutionRun, error) {
	if !from.Valid() || !to.Valid() {
		return project.ExecutionRun{}, fmt.Errorf("execution runs: invalid transition %q -> %q", from, to)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if from == to {
		current, err := r.Get(ctx, id)
		if err != nil {
			return project.ExecutionRun{}, err
		}
		if current.State != to || current.Generation != generation {
			return current, fmt.Errorf("%w: run %s is %s at generation %d, not %s at %d",
				delegate_jobs.ErrRunGenerationConflict, id, current.State, current.Generation, from, generation)
		}
		return current, nil
	}
	return r.casUpdate(ctx, id, `UPDATE execution_runs
		SET state = ?, generation = generation + 1, updated_at = ?
		WHERE id = ? AND state = ? AND generation = ?`,
		string(to), at, id, string(from), generation)
}

// AttachJob binds the dispatched Job to an authorized run. The CAS is on
// (authorized, generation); a replay of the same Job on the dispatched run is
// the same fact and returns it, while another Job is a conflict.
func (r *ExecutionRunRepositorySQLite) AttachJob(ctx context.Context, id, jobID string, generation int64) (project.ExecutionRun, error) {
	if strings.TrimSpace(jobID) == "" {
		return project.ExecutionRun{}, fmt.Errorf("execution runs: job id is required to attach it to %s", id)
	}
	res, err := r.db.ExecContext(ctx, `UPDATE execution_runs
		SET job_id = ?, state = ?, generation = generation + 1, updated_at = ?
		WHERE id = ? AND state = ? AND generation = ?`,
		jobID, string(project.RunStateDispatched), time.Now().UTC(),
		id, string(project.RunStateAuthorized), generation)
	if err != nil {
		return project.ExecutionRun{}, fmt.Errorf("execution runs: attach job to %s: %w", id, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return project.ExecutionRun{}, err
	}
	current, err := r.Get(ctx, id)
	if err != nil {
		return project.ExecutionRun{}, err
	}
	if affected == 1 {
		return current, nil
	}
	if current.References.JobID == jobID && current.State != project.RunStateAuthorized {
		// A concurrent dispatch of the same Job already confirmed the fact.
		return current, nil
	}
	return current, fmt.Errorf("%w: run %s is %s at generation %d bound to job %q, not job %q",
		delegate_jobs.ErrRunGenerationConflict, id, current.State, current.Generation, current.References.JobID, jobID)
}

// Record stores one reconciliation observation under a CAS on
// (state, generation), incrementing generation. The caller derives refs from
// the full run, so overwriting all four reference columns is idempotent.
func (r *ExecutionRunRepositorySQLite) Record(ctx context.Context, id string, from project.RunState, generation int64, to project.RunState, refs project.RunReferences, at time.Time) (project.ExecutionRun, error) {
	if !from.Valid() || !to.Valid() {
		return project.ExecutionRun{}, fmt.Errorf("execution runs: invalid observation %q -> %q", from, to)
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return r.casUpdate(ctx, id, `UPDATE execution_runs
		SET state = ?, attempt_id = ?, lineage_id = ?, step_id = ?, generation = generation + 1, updated_at = ?
		WHERE id = ? AND state = ? AND generation = ?`,
		string(to), refs.AttemptID, refs.LineageID, refs.StepID, at, id, string(from), generation)
}
