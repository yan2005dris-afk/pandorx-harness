package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func appendJobEventTx(ctx context.Context, tx claimStatement, jobID, fromState, actor, cause string) error {
	return appendJobEventDetailTx(ctx, tx, jobID, fromState, actor, cause, "")
}

// maxJobEventDetail bounds the audit detail stored with an event.
const maxJobEventDetail = 512

// appendJobEventDetailTx appends one durable event with an optional sanitized
// JSON detail. Callers that have nothing to add keep using appendJobEventTx.
func appendJobEventDetailTx(ctx context.Context, tx claimStatement, jobID, fromState, actor, cause, detail string) error {
	var groupID, ticketID, state, lineageID sql.NullString
	var generation int64
	if err := tx.QueryRowContext(ctx, `SELECT group_id, ticket_id, state, lineage_id, lease_generation FROM delegation_jobs WHERE id = ?`, jobID).
		Scan(&groupID, &ticketID, &state, &lineageID, &generation); err != nil {
		return fmt.Errorf("read job event metadata: %w", err)
	}
	detail = strings.TrimSpace(detail)
	if len(detail) > maxJobEventDetail {
		detail = detail[:maxJobEventDetail]
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO delegation_group_events
		(group_id, kind, job_id, ticket_id, from_state, state, lineage_id, actor, cause_code, lease_generation, detail, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)`,
		groupID, project.GroupEventJobState, jobID, ticketID, nullString(fromState), state, lineageID, actor, cause, generation, nullString(detail))
	return err
}

func (r *DelegateJobRepositorySQLite) mutateWithEvent(ctx context.Context, jobID, fromState, actor, cause string, noRows error, query string, args ...any) error {
	return r.mutateWithEventAndAttempt(ctx, jobID, fromState, actor, cause, noRows, nil, query, args...)
}

type delegateAttemptUpdate struct {
	lease      delegate_jobs.Lease
	state      project.DelegateAttemptState
	provider   string
	model      string
	resultCode string
	errorCode  string
	lineageID  string
	stepID     string
	finishedAt time.Time
}

func (r *DelegateJobRepositorySQLite) mutateWithEventAndAttempt(ctx context.Context, jobID, fromState, actor, cause string, noRows error, attempt *delegateAttemptUpdate, query string, args ...any) error {
	return r.mutateWithEventDetailAndAttempt(ctx, jobID, fromState, actor, cause, noRows, attempt, "", query, args...)
}

func (r *DelegateJobRepositorySQLite) mutateWithEventDetailAndAttempt(ctx context.Context, jobID, fromState, actor, cause string, noRows error, attempt *delegateAttemptUpdate, detail, query string, args ...any) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin lifecycle transition: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return noRows
	}
	if attempt != nil {
		res, err := tx.ExecContext(ctx, `UPDATE delegation_attempts
			SET state = ?, provider = COALESCE(NULLIF(?, ''), provider), model = COALESCE(NULLIF(?, ''), model),
				result_code = COALESCE(NULLIF(?, ''), result_code), error_code = COALESCE(NULLIF(?, ''), error_code),
				lineage_id = COALESCE(NULLIF(?, ''), lineage_id), step_id = COALESCE(NULLIF(?, ''), step_id), finished_at = ?
			WHERE id = ? AND job_id = ? AND lease_generation = ? AND claimed_by = ?
			  AND state IN ('claimed', 'running')`,
			string(attempt.state), attempt.provider, attempt.model, sanitizeAttemptCode(attempt.resultCode), sanitizeAttemptCode(attempt.errorCode),
			nullString(attempt.lineageID).String, nullString(attempt.stepID).String, attempt.finishedAt,
			attempt.lease.AttemptID, attempt.lease.JobID, attempt.lease.Generation, attempt.lease.WorkerID)
		if err != nil {
			return fmt.Errorf("update attempt lifecycle: %w", err)
		}
		attemptRows, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if attemptRows == 0 {
			return delegate_jobs.ErrLeaseLost
		}
	}
	if err := appendJobEventDetailTx(ctx, tx, jobID, fromState, actor, cause, detail); err != nil {
		return fmt.Errorf("append lifecycle event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit lifecycle transition: %w", err)
	}
	return nil
}

func sanitizeAttemptCode(code string) string {
	code = strings.TrimSpace(strings.ToLower(code))
	if len(code) > 64 {
		return ""
	}
	for _, r := range code {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			continue
		}
		return ""
	}
	return code
}

func scanJobEvent(row interface{ Scan(...any) error }) (project.DelegateJobEvent, error) {
	var event project.DelegateJobEvent
	var groupID, ticketID, fromState, state, lineageID, actor, cause, detail sql.NullString
	var generation sql.NullInt64
	err := row.Scan(&event.Cursor, &groupID, &event.Kind, &event.JobID, &ticketID, &fromState, &state, &lineageID, &actor, &cause, &generation, &event.Repository, &event.PRNumber, &event.PRSHA, &event.PRURL, &event.CreatedAt, &detail)
	event.GroupID, event.TicketID, event.FromState, event.State = groupID.String, ticketID.String, fromState.String, state.String
	event.LineageID, event.Actor, event.CauseCode = lineageID.String, actor.String, cause.String
	event.LeaseGeneration = generation.Int64
	event.Detail = detail.String
	return event, err
}

func (r *DelegateJobRepositorySQLite) ListJobEvents(ctx context.Context, jobID string, afterCursor int64, limit int) ([]project.DelegateJobEvent, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return nil, fmt.Errorf("delegate_jobs: job id is required")
	}
	if afterCursor < 0 {
		return nil, fmt.Errorf("delegate_jobs: event cursor must not be negative")
	}
	if limit <= 0 {
		limit = 1000
	} else if limit > 10000 {
		limit = 10000
	}
	rows, err := r.db.QueryContext(ctx, `SELECT cursor, group_id, kind, COALESCE(job_id,''), COALESCE(ticket_id,''), from_state, state, lineage_id, actor, cause_code, lease_generation, COALESCE(repository,''), COALESCE(pr_number,0), COALESCE(pr_sha,''), COALESCE(pr_url,''), created_at, detail FROM delegation_group_events WHERE job_id = ? AND cursor > ? ORDER BY cursor LIMIT ?`, jobID, afterCursor, limit)
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: list job events: %w", err)
	}
	defer rows.Close()
	var events []project.DelegateJobEvent
	for rows.Next() {
		event, err := scanJobEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("delegate_jobs: scan job event: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delegate_jobs: iterate job events: %w", err)
	}
	return events, nil
}
