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

var _ delegate_jobs.GroupRepository = (*DelegateJobRepositorySQLite)(nil)
var _ delegate_jobs.GroupCancellationRepository = (*DelegateJobRepositorySQLite)(nil)

func (r *DelegateJobRepositorySQLite) ensureGroup(ctx context.Context, job *project.DelegateJob) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delegate_jobs: begin group registration: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.ensureGroupTx(ctx, tx, job); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delegate_jobs: commit group registration: %w", err)
	}
	return nil
}

func (r *DelegateJobRepositorySQLite) ensureGroupTx(ctx context.Context, tx *sql.Tx, job *project.DelegateJob) error {
	if job.GroupID == "" {
		if job.AuthorizePRReview != nil {
			return errors.New("delegate_jobs: PR review authorization requires a group")
		}
		return nil
	}

	createdAt := job.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	authorize := false
	if job.AuthorizePRReview != nil {
		authorize = *job.AuthorizePRReview
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO delegation_job_groups (id, authorize_pr_review, created_at)
		VALUES (?, ?, ?)
		ON CONFLICT(id) DO NOTHING`, job.GroupID, authorize, createdAt); err != nil {
		return fmt.Errorf("delegate_jobs: register group: %w", err)
	}
	var storedAuthorization bool
	if err := tx.QueryRowContext(ctx, `SELECT authorize_pr_review FROM delegation_job_groups WHERE id = ?`, job.GroupID).Scan(&storedAuthorization); err != nil {
		return fmt.Errorf("delegate_jobs: read group authorization: %w", err)
	}
	if job.AuthorizePRReview != nil && storedAuthorization != *job.AuthorizePRReview {
		return fmt.Errorf("delegate_jobs: group %q already has different PR review authorization", job.GroupID)
	}
	return nil
}

func (r *DelegateJobRepositorySQLite) Group(ctx context.Context, groupID string) (*project.DelegateJobGroup, error) {
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return nil, fmt.Errorf("delegate_jobs: group id is required")
	}
	var group project.DelegateJobGroup
	err := r.db.QueryRowContext(ctx, `
		SELECT id, authorize_pr_review, created_at
		FROM delegation_job_groups WHERE id = ?`, groupID).Scan(&group.ID, &group.AuthorizePRReview, &group.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, delegate_jobs.ErrGroupNotFound
		}
		return nil, fmt.Errorf("delegate_jobs: get group: %w", err)
	}
	return &group, nil
}

func (r *DelegateJobRepositorySQLite) ListGroup(ctx context.Context, groupID string) ([]project.DelegateJob, error) {
	if _, err := r.Group(ctx, groupID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+delegateJobColumns+`
		FROM delegation_jobs WHERE group_id = ? ORDER BY seq ASC`, strings.TrimSpace(groupID))
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: list group jobs: %w", err)
	}
	defer rows.Close()
	var jobs []project.DelegateJob
	for rows.Next() {
		job, err := scanDelegateJob(rows)
		if err != nil {
			return nil, fmt.Errorf("delegate_jobs: scan group job: %w", err)
		}
		jobs = append(jobs, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delegate_jobs: iterate group jobs: %w", err)
	}
	return jobs, nil
}

// RequestGroupCancellation applies the individual cancellation CAS to every
// member of a group inside one transaction. It never overwrites a terminal Job:
// queued members become cancelled, running members with a live lease and
// matching Attempt become cancelling, and every other member is reported with
// its unchanged state. Repeating the call is idempotent because each CAS only
// writes (and appends an event) while the member still matches.
func (r *DelegateJobRepositorySQLite) RequestGroupCancellation(ctx context.Context, groupID, reason string) (delegate_jobs.GroupCancellation, error) {
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return delegate_jobs.GroupCancellation{}, fmt.Errorf("delegate_jobs: group id is required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return delegate_jobs.GroupCancellation{}, fmt.Errorf("delegate_jobs: begin group cancellation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM delegation_job_groups WHERE id = ?`, groupID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return delegate_jobs.GroupCancellation{}, delegate_jobs.ErrGroupNotFound
		}
		return delegate_jobs.GroupCancellation{}, fmt.Errorf("delegate_jobs: read group for cancellation: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM delegation_jobs WHERE group_id = ? ORDER BY seq ASC`, groupID)
	if err != nil {
		return delegate_jobs.GroupCancellation{}, fmt.Errorf("delegate_jobs: list group for cancellation: %w", err)
	}
	var memberIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return delegate_jobs.GroupCancellation{}, fmt.Errorf("delegate_jobs: scan group member: %w", err)
		}
		memberIDs = append(memberIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return delegate_jobs.GroupCancellation{}, fmt.Errorf("delegate_jobs: iterate group members: %w", err)
	}
	if err := rows.Close(); err != nil {
		return delegate_jobs.GroupCancellation{}, fmt.Errorf("delegate_jobs: close group members: %w", err)
	}
	result := delegate_jobs.GroupCancellation{GroupID: groupID, Members: make([]delegate_jobs.GroupCancellationMember, 0, len(memberIDs))}
	for _, id := range memberIDs {
		member, err := r.requestGroupMemberCancellationTx(ctx, tx, id, reason)
		if err != nil {
			return delegate_jobs.GroupCancellation{}, err
		}
		if member.Changed {
			result.Changed++
		}
		result.Members = append(result.Members, member)
	}
	if err := tx.Commit(); err != nil {
		return delegate_jobs.GroupCancellation{}, fmt.Errorf("delegate_jobs: commit group cancellation: %w", err)
	}
	return result, nil
}

// requestGroupMemberCancellationTx classifies one member and applies the shared
// cancellation CAS only when the lifecycle has a transition for it. Paused
// Jobs are reported untouched because their human cancellation transition is
// delivered by WU4; terminal Jobs are never rewritten.
func (r *DelegateJobRepositorySQLite) requestGroupMemberCancellationTx(ctx context.Context, tx *sql.Tx, id, reason string) (delegate_jobs.GroupCancellationMember, error) {
	member := delegate_jobs.GroupCancellationMember{JobID: id}
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state, COALESCE(cancel_reason, '') FROM delegation_jobs WHERE id = ?`, id).
		Scan(&state, &member.CancelReason); err != nil {
		return member, fmt.Errorf("delegate_jobs: read group member %s: %w", id, err)
	}
	member.State = project.DelegateJobState(state)
	switch member.State {
	case project.DelegateJobDone, project.DelegateJobFailed, project.DelegateJobExpired, project.DelegateJobSkipped:
		member.Outcome = delegate_jobs.GroupMemberSkippedTerminal
		return member, nil
	case project.DelegateJobCancelled:
		member.Outcome = delegate_jobs.GroupMemberAlreadyCancelled
		return member, nil
	case project.DelegateJobNeedsInput, project.DelegateJobAwaitingReviewApproval:
		member.Outcome = delegate_jobs.GroupMemberSkippedPaused
		return member, nil
	}
	cancellation, err := r.requestCancellationTx(ctx, tx, id, reason)
	if err != nil {
		if errors.Is(err, delegate_jobs.ErrNotCancelable) {
			member.Outcome = delegate_jobs.GroupMemberNotCancelable
			return member, nil
		}
		return member, err
	}
	member.State = cancellation.State
	member.CancelReason = cancellation.CancelReason
	member.AttemptID = cancellation.AttemptID
	member.LeaseGeneration = cancellation.LeaseGeneration
	member.Changed = cancellation.Changed
	switch {
	case cancellation.State == project.DelegateJobCancelled && cancellation.Changed:
		member.Outcome = delegate_jobs.GroupMemberCancelled
	case cancellation.State == project.DelegateJobCancelled:
		member.Outcome = delegate_jobs.GroupMemberAlreadyCancelled
	case cancellation.Changed:
		member.Outcome = delegate_jobs.GroupMemberCancelling
	default:
		member.Outcome = delegate_jobs.GroupMemberAlreadyCancelling
	}
	return member, nil
}

func (r *DelegateJobRepositorySQLite) ListGroupEvents(ctx context.Context, groupID string, cursor int64, limit int) ([]project.DelegateJobGroupEvent, error) {
	if cursor < 0 {
		return nil, fmt.Errorf("delegate_jobs: group event cursor must not be negative")
	}
	if _, err := r.Group(ctx, groupID); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 1000
	} else if limit > 10000 {
		limit = 10000
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT cursor, group_id, kind, COALESCE(job_id, ''), COALESCE(ticket_id, ''),
			from_state, COALESCE(state, ''), COALESCE(lineage_id, ''), actor, cause_code, lease_generation, COALESCE(repository, ''),
			COALESCE(pr_number, 0), COALESCE(pr_sha, ''), COALESCE(pr_url, ''), created_at
		FROM delegation_group_events
		WHERE group_id = ? AND cursor > ? ORDER BY cursor ASC LIMIT ?`, strings.TrimSpace(groupID), cursor, limit)
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: list group events: %w", err)
	}
	defer rows.Close()
	var events []project.DelegateJobGroupEvent
	for rows.Next() {
		var event project.DelegateJobGroupEvent
		var fromState, actor, cause sql.NullString
		var generation sql.NullInt64
		if err := rows.Scan(&event.Cursor, &event.GroupID, &event.Kind, &event.JobID, &event.TicketID,
			&fromState, &event.State, &event.LineageID, &actor, &cause, &generation, &event.Repository, &event.PRNumber, &event.PRSHA, &event.PRURL, &event.CreatedAt); err != nil {
			return nil, fmt.Errorf("delegate_jobs: scan group event: %w", err)
		}
		event.FromState, event.Actor, event.CauseCode, event.LeaseGeneration = fromState.String, actor.String, cause.String, generation.Int64
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delegate_jobs: iterate group events: %w", err)
	}
	return events, nil
}

func (r *DelegateJobRepositorySQLite) RecordPRPublished(ctx context.Context, event project.PRPublishedEvent) (bool, error) {
	event.GroupID = strings.TrimSpace(event.GroupID)
	event.Repository = strings.ToLower(strings.TrimSpace(event.Repository))
	event.SHA = strings.ToLower(strings.TrimSpace(event.SHA))
	event.URL = strings.ToLower(strings.TrimSpace(event.URL))
	if event.GroupID == "" {
		return false, fmt.Errorf("delegate_jobs: group id is required")
	}
	if !validRepositoryName(event.Repository) {
		return false, fmt.Errorf("delegate_jobs: repository must be owner/name")
	}
	if event.Number < 1 {
		return false, fmt.Errorf("delegate_jobs: pull request number must be positive")
	}
	if !validCommitSHA(event.SHA) {
		return false, fmt.Errorf("delegate_jobs: pull request SHA must be 40 or 64 hexadecimal characters")
	}
	if event.URL == "" {
		event.URL = fmt.Sprintf("https://github.com/%s/pull/%d", event.Repository, event.Number)
	} else if event.URL != fmt.Sprintf("https://github.com/%s/pull/%d", event.Repository, event.Number) {
		return false, fmt.Errorf("delegate_jobs: pull request URL does not match the repository and number")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("delegate_jobs: begin PR event: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `
		INSERT INTO delegation_group_pr_events (repository, pr_number, sha, group_id, url, created_at)
		SELECT ?, ?, ?, ?, ?, ? WHERE EXISTS (
			SELECT 1 FROM delegation_job_groups WHERE id = ?
		)
		ON CONFLICT(repository, pr_number, sha) DO NOTHING`, event.Repository, event.Number, event.SHA, event.GroupID, event.URL, time.Now().UTC(), event.GroupID)
	if err != nil {
		return false, fmt.Errorf("delegate_jobs: record PR event: %w", err)
	}
	created, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delegate_jobs: record PR event result: %w", err)
	}
	if created == 0 {
		var existingGroupID string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM delegation_job_groups WHERE id = ?`, event.GroupID).Scan(&existingGroupID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return false, delegate_jobs.ErrGroupNotFound
			}
			return false, fmt.Errorf("delegate_jobs: verify PR event group: %w", err)
		}
	}
	if created == 1 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO delegation_group_events (group_id, kind, repository, pr_number, pr_sha, pr_url, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, event.GroupID, project.GroupEventPRPublished, event.Repository, event.Number, event.SHA, event.URL, time.Now().UTC()); err != nil {
			return false, fmt.Errorf("delegate_jobs: append PR group event: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("delegate_jobs: commit PR event: %w", err)
	}
	return created == 1, nil
}

// PRPublishedOwner returns the group that first recorded repo/PR/SHA, which
// owns the one review allowed for that commit.
func (r *DelegateJobRepositorySQLite) PRPublishedOwner(ctx context.Context, repository string, number int, sha string) (string, error) {
	var groupID string
	err := r.db.QueryRowContext(ctx, `
		SELECT group_id FROM delegation_group_pr_events
		WHERE repository = ? AND pr_number = ? AND sha = ?`,
		strings.ToLower(strings.TrimSpace(repository)), number, strings.ToLower(strings.TrimSpace(sha))).Scan(&groupID)
	if err != nil {
		return "", fmt.Errorf("delegate_jobs: read PR event owner: %w", err)
	}
	return groupID, nil
}

func validRepositoryName(repository string) bool {
	parts := strings.Split(repository, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return false
	}
	for _, r := range repository {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' || r == '/') {
			return false
		}
	}
	return parts[0] != "." && parts[0] != ".." && parts[1] != "." && parts[1] != ".." &&
		!strings.HasPrefix(parts[0], ".") && !strings.HasSuffix(parts[0], ".") && !strings.HasPrefix(parts[1], ".") && !strings.HasSuffix(parts[1], ".")
}

func validCommitSHA(sha string) bool {
	if len(sha) != 40 && len(sha) != 64 {
		return false
	}
	for _, r := range sha {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
