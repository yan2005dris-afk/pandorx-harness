package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// DelegateJobRepositorySQLite implements JobRepository using SQLite.
type DelegateJobRepositorySQLite struct {
	db *sql.DB
}

// NewDelegateJobRepositorySQLite creates a new SQLite-backed JobRepository.
func NewDelegateJobRepositorySQLite(db *sql.DB) *DelegateJobRepositorySQLite {
	return &DelegateJobRepositorySQLite{db: db}
}

// Ensure the JobRepository interface is satisfied at compile time.
var _ delegate_jobs.JobRepository = (*DelegateJobRepositorySQLite)(nil)
var _ delegate_jobs.LeaseVerifier = (*DelegateJobRepositorySQLite)(nil)
var _ delegate_jobs.CancellationReconciler = (*DelegateJobRepositorySQLite)(nil)

const delegateJobColumns = `id, seq, role, provider, model, task, phase, ticket_id, group_id, base_branch, resume, skills, idempotency_key, state, question, user_answer, require_review_approval, lineage_id, step_id, output, error, created_at, claimed_by, lease_expires_at, finished_at, result_code, question_details, lease_generation, queued_at, started_at, heartbeat_at, request_hash, max_attempts, retry_count, next_attempt_at, last_error_code, cancel_reason, priority, required_capabilities, budget_lines, execution_timeout_ms, checkpoint_id, answer_command_id, answered_by, answered_at, max_tokens, max_cost_usd, max_turns`

const (
	cancellationIndeterminateCode    = "cancellation_indeterminate"
	cancellationIndeterminateMessage = "cancellation could not be confirmed; the managed process may still be running, artifacts may be partial, and external effects were not rolled back"
)

func scanDelegateJob(row interface {
	Scan(dest ...any) error
}) (*project.DelegateJob, error) {
	var job project.DelegateJob
	var skillsRaw, details, requiredCapabilities sql.NullString
	var ticketID, groupID, baseBranch, idempotencyKey, requestHash, question, userAnswer, lineageID, stepID, output, errMsg, claimedBy, resultCode, lastErrorCode, cancelReason sql.NullString
	var checkpointID, answerCommandID, answeredBy sql.NullString
	var leaseExpiresAt, finishedAt, nextAttemptAt sql.NullTime
	var queuedAt, startedAt, heartbeatAt, answeredAt sql.NullTime
	var createdAt time.Time
	err := row.Scan(
		&job.ID, &job.Seq, &job.Role, &job.Provider, &job.Model, &job.Task, &job.Phase,
		&ticketID, &groupID, &baseBranch, &job.Resume, &skillsRaw, &idempotencyKey, &job.State, &question, &userAnswer, &job.RequireReviewApproval,
		&lineageID, &stepID, &output, &errMsg, &createdAt, &claimedBy, &leaseExpiresAt, &finishedAt, &resultCode, &details, &job.LeaseGeneration,
		&queuedAt, &startedAt, &heartbeatAt, &requestHash, &job.MaxAttempts, &job.RetryCount, &nextAttemptAt, &lastErrorCode, &cancelReason,
		&job.Priority, &requiredCapabilities, &job.BudgetLines, &job.ExecutionTimeoutMS,
		&checkpointID, &answerCommandID, &answeredBy, &answeredAt,
		&job.MaxTokens, &job.MaxCostUSD, &job.MaxTurns,
	)
	if err != nil {
		return nil, err
	}
	job.TicketID = ticketID.String
	job.GroupID = groupID.String
	job.BaseBranch = baseBranch.String
	job.IdempotencyKey = idempotencyKey.String
	job.RequestHash = requestHash.String
	job.Question = question.String
	job.HasInputCheckpoint = details.Valid
	if details.Valid {
		var q sdomain.InputQuestion
		if err := json.Unmarshal([]byte(details.String), &q); err != nil {
			return nil, err
		}
		job.Options, job.MultiSelect = q.Options, q.MultiSelect
	}
	job.UserAnswer = userAnswer.String
	job.LineageID = lineageID.String
	job.StepID = stepID.String
	job.Output = output.String
	job.Error = errMsg.String
	job.ResultCode = resultCode.String
	job.LastErrorCode = lastErrorCode.String
	job.CancelReason = cancelReason.String
	job.CheckpointID = checkpointID.String
	job.AnswerCommandID = answerCommandID.String
	job.AnsweredBy = answeredBy.String
	if answeredAt.Valid {
		job.AnsweredAt = answeredAt.Time
	}
	job.ClaimedBy = claimedBy.String
	job.CreatedAt = createdAt
	if leaseExpiresAt.Valid {
		job.LeaseExpiresAt = leaseExpiresAt.Time
	}
	if finishedAt.Valid {
		job.FinishedAt = finishedAt.Time
	}
	if nextAttemptAt.Valid {
		job.NextAttemptAt = nextAttemptAt.Time
	}
	if queuedAt.Valid {
		job.QueuedAt = queuedAt.Time
	}
	if startedAt.Valid {
		job.StartedAt = startedAt.Time
	}
	if heartbeatAt.Valid {
		job.HeartbeatAt = heartbeatAt.Time
	}
	if skillsRaw.Valid && strings.TrimSpace(skillsRaw.String) != "" && strings.TrimSpace(skillsRaw.String) != "[]" {
		var skills []string
		if err := json.Unmarshal([]byte(skillsRaw.String), &skills); err != nil {
			// Legacy: if skills stored as plain string (should not happen), keep empty.
			return nil, fmt.Errorf("delegate_jobs: decode skills: %w", err)
		}
		job.Skills = skills
	} else {
		job.Skills = nil
	}
	if requiredCapabilities.Valid && strings.TrimSpace(requiredCapabilities.String) != "" && strings.TrimSpace(requiredCapabilities.String) != "[]" {
		var capabilities []string
		if err := json.Unmarshal([]byte(requiredCapabilities.String), &capabilities); err != nil {
			return nil, fmt.Errorf("delegate_jobs: decode required capabilities: %w", err)
		}
		job.RequiredCapabilities = capabilities
	}
	return &job, nil
}

func marshalSkills(values []string) (string, error) {
	if len(values) == 0 {
		return "[]", nil
	}
	b, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("delegate_jobs: encode string list: %w", err)
	}
	return string(b), nil
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{Valid: false}
	}
	return sql.NullString{String: s, Valid: true}
}

func nullTime(t time.Time) sql.NullTime {
	if t.IsZero() {
		return sql.NullTime{Valid: false}
	}
	return sql.NullTime{Time: t, Valid: true}
}

// MaxSeq returns the maximum sequence number used.
func (r *DelegateJobRepositorySQLite) MaxSeq(ctx context.Context) (int, error) {
	var max sql.NullInt64
	err := r.db.QueryRowContext(ctx, "SELECT MAX(seq) FROM delegation_jobs").Scan(&max)
	if err != nil {
		return 0, fmt.Errorf("delegate_jobs: max seq: %w", err)
	}
	if !max.Valid {
		return 0, nil
	}
	return int(max.Int64), nil
}

// CountQueued returns the number of queued jobs.
func (r *DelegateJobRepositorySQLite) CountQueued(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM delegation_jobs WHERE state = 'queued'").Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("delegate_jobs: count queued: %w", err)
	}
	return n, nil
}

// Enqueue writes a new job row before the tool responds, so a work enqueued
// survives the death of the client.
func (r *DelegateJobRepositorySQLite) Enqueue(ctx context.Context, job *project.DelegateJob) error {
	if job == nil {
		return fmt.Errorf("delegate_jobs: job is nil")
	}
	skillsJSON, err := marshalSkills(job.Skills)
	if err != nil {
		return err
	}
	capabilitiesJSON, err := marshalSkills(job.RequiredCapabilities)
	if err != nil {
		return err
	}
	createdAt := job.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
		job.CreatedAt = createdAt
	}
	if job.State == "" {
		job.State = string(project.DelegateJobQueued)
	}
	if job.MaxAttempts == 0 {
		job.MaxAttempts = int(project.DelegateRecoveryDefaultMaxAttempts)
	}
	if job.MaxAttempts < 1 || job.MaxAttempts > int(project.DelegateRecoveryDefaultMaxAttempts) {
		return fmt.Errorf("delegate_jobs: max_attempts must be between 1 and %d", project.DelegateRecoveryDefaultMaxAttempts)
	}
	if err := project.ValidateDelegateJobPriority(job.Priority); err != nil {
		return fmt.Errorf("delegate_jobs: %w", err)
	}
	if err := project.ValidateExecutionTimeout(job.ExecutionTimeoutMS); err != nil {
		return fmt.Errorf("delegate_jobs: %w", err)
	}
	if err := job.ExecutionBudget().Validate(); err != nil {
		return fmt.Errorf("delegate_jobs: %w", err)
	}
	if err := project.ValidateDelegateJobTransition("", project.DelegateJobState(job.State), project.DelegateJobActorEnqueue); err != nil {
		return fmt.Errorf("delegate_jobs: enqueue transition: %w", err)
	}
	job.GroupID = strings.TrimSpace(job.GroupID)
	job.IdempotencyKey = strings.TrimSpace(job.IdempotencyKey)
	if job.RequestHash == "" {
		requestHash, err := delegate_jobs.RequestHash(job)
		if err != nil {
			return err
		}
		job.RequestHash = requestHash
	}
	if job.IdempotencyKey != "" {
		stored, err := r.FindByIdempotencyKey(ctx, job.IdempotencyKey)
		if err == nil && stored != nil {
			if err := reconcileIdempotentRequest(stored, job); err != nil {
				return err
			}
			if stored.GroupID == job.GroupID && job.GroupID != "" {
				if err := r.ensureGroup(ctx, job); err != nil {
					return err
				}
			}
			*job = *stored
			return nil
		}
		if err != nil && !errors.Is(err, delegate_jobs.ErrNotFound) {
			return err
		}
	}
	// A keyed request must create or recover its own durable identity, even
	// when a different request happens to have the same task text.
	if job.IdempotencyKey == "" && job.State == string(project.DelegateJobQueued) {
		existing, err := r.findExistingQueued(ctx, job.RequestHash, job.TicketID)
		if err != nil {
			return err
		}
		if existing != nil {
			if job.GroupID != "" {
				if err := r.ensureGroup(ctx, job); err != nil {
					return err
				}
			}
			*job = *existing
			return nil
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delegate_jobs: begin enqueue: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.ensureGroupTx(ctx, tx, job); err != nil {
		return err
	}
	// Fail closed on a sealed batch: a dispatch that arrives after the
	// cascade seal must neither create an orphan Job nor reopen the batch.
	// The check shares this write transaction with the INSERT, so a seal that
	// commits first is seen here, and one that commits after this transaction
	// reads the new Job (or the write fails on the stale snapshot).
	if job.GroupID != "" {
		var sealed int
		if err := tx.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM delegation_child_decisions
			WHERE batch_id = ? AND results_json IS NOT NULL`, job.GroupID).Scan(&sealed); err != nil {
			return fmt.Errorf("delegate_jobs: check sealed child batch: %w", err)
		}
		if sealed > 0 {
			return fmt.Errorf("%w: %s", delegate_jobs.ErrChildBatchSealed, job.GroupID)
		}
	}
	// INSERT ... SELECT acquires SQLite's write lock before inspecting the
	// key and sequence, so concurrent processes cannot insert the same key.
	result, err := tx.ExecContext(ctx, `
		INSERT INTO delegation_jobs (
			id, seq, role, provider, model, task, phase, ticket_id, group_id, base_branch, resume, skills, idempotency_key, request_hash, max_attempts, retry_count, next_attempt_at, last_error_code, state,
			question, user_answer, require_review_approval, lineage_id, step_id, output, error, created_at, claimed_by,
			lease_expires_at, queued_at, started_at, heartbeat_at, finished_at, priority, required_capabilities, budget_lines, execution_timeout_ms, max_tokens, max_cost_usd, max_turns
		)
		SELECT ?, COALESCE(NULLIF(?, 0), (SELECT COALESCE(MAX(seq), 0) + 1 FROM delegation_jobs)),
			?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE ? = '' OR NOT EXISTS (SELECT 1 FROM delegation_jobs WHERE idempotency_key = ?)`,
		job.ID, job.Seq, job.Role, job.Provider, job.Model, job.Task, job.Phase,
		nullString(job.TicketID), nullString(job.GroupID), nullString(job.BaseBranch), job.Resume, skillsJSON, nullString(job.IdempotencyKey), job.RequestHash,
		job.MaxAttempts, job.RetryCount, nullTime(job.NextAttemptAt), nullString(job.LastErrorCode), job.State,
		nullString(job.Question), nullString(job.UserAnswer), job.RequireReviewApproval,
		nullString(job.LineageID), nullString(job.StepID), nullString(job.Output), nullString(job.Error),
		createdAt, nullString(job.ClaimedBy), nullTime(job.LeaseExpiresAt),
		nullTime(job.QueuedAt), nullTime(job.StartedAt), nullTime(job.HeartbeatAt), nullTime(job.FinishedAt), job.Priority, capabilitiesJSON, job.BudgetLines, job.ExecutionTimeoutMS,
		job.MaxTokens, job.MaxCostUSD, job.MaxTurns,
		job.IdempotencyKey, job.IdempotencyKey,
	)
	if err != nil {
		return fmt.Errorf("delegate_jobs: enqueue: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		if err := tx.Rollback(); err != nil {
			return fmt.Errorf("delegate_jobs: rollback duplicate enqueue: %w", err)
		}
		stored, err := r.FindByIdempotencyKey(ctx, job.IdempotencyKey)
		if err != nil {
			return err
		}
		if err := reconcileIdempotentRequest(stored, job); err != nil {
			return err
		}
		*job = *stored
		return nil
	}
	if err := appendJobEventTx(ctx, tx, job.ID, "", project.JobEventActorSystem, project.JobEventCauseCreated); err != nil {
		return fmt.Errorf("delegate_jobs: append enqueue event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delegate_jobs: commit enqueue: %w", err)
	}
	if job.Seq == 0 {
		stored, err := r.Get(ctx, job.ID)
		if err != nil {
			return err
		}
		*job = *stored
	}
	return nil
}

// claimAttempts is how many times a worker retries a claim before it starts
// a new round. Every retry moves to a different job, so the budget only has
// to be large enough to cover the jobs a worker can lose in a row.
const claimAttempts = 64

// claimStatement is the statement surface shared by *sql.DB, *sql.Tx and
// *sql.Conn: the claim runs in both a plain and an immediate transaction.
type claimStatement interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Claim atomically claims a queued job (or running with expired lease), marks it
// running with claimed_by and lease_expires_at, and returns it.
//
// The claim is a compare-and-set: the UPDATE carries the predicate, so SQLite
// decides the winner and two workers can never own the same job. A worker
// that loses the race retries with the row it lost excluded, so it always
// moves to another job instead of fighting over the same one until it gives
// up and leaves the job queued for nobody.
func (r *DelegateJobRepositorySQLite) Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*project.DelegateJob, error) {
	claimedBy, leaseTTL = normalizeClaim(claimedBy, leaseTTL)
	// lost is the row this worker lost the race for.
	lost := ""
	for {
		for attempt := 0; attempt < claimAttempts; attempt++ {
			job, lostID, err := r.claimOnce(ctx, claimedBy, leaseTTL, lost)
			if err != nil {
				if errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
					if lost != "" {
						// The excluded row may have become claimable again
						// (its lease expired): start a new round without it.
						lost = ""
						continue
					}
					return nil, delegate_jobs.ErrNoQueuedJob
				}
				// Busy/locked under contention: retry briefly instead of
				// failing the claim.
				if isSQLiteContention(err) {
					time.Sleep(20 * time.Millisecond)
					continue
				}
				return nil, err
			}
			if lostID != "" {
				lost = lostID
				continue
			}
			return job, nil
		}
		// The round ran out of attempts. The queue is only empty when there
		// is nothing left to claim; otherwise the work is still there and
		// this worker waits for it instead of reporting an empty queue.
		n, err := r.CountQueued(ctx)
		if err != nil || n == 0 {
			return nil, delegate_jobs.ErrNoQueuedJob
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		lost = ""
	}
}

// ClaimScheduled claims the best eligible job under the shared scheduling
// policy of the workspace database: capacity limits, anti-starvation
// promotion and provider cooldowns. The leased-job count and the claim CAS run
// in one transaction holding SQLite's write lock from its first statement, so
// two workers can never both take the last slot. A saturated or cooled scope
// only excludes itself: another scope with capacity is claimed in the same
// pass. The zero policy reproduces the historical priority/FIFO claim.
func (r *DelegateJobRepositorySQLite) ClaimScheduled(ctx context.Context, claimedBy string, leaseTTL time.Duration, policy project.SchedulingPolicy) (*project.DelegateJob, error) {
	claimedBy, leaseTTL = normalizeClaim(claimedBy, leaseTTL)
	for {
		now := time.Now().UTC()
		if err := r.reconcileCancellingJobs(ctx); err != nil {
			return nil, fmt.Errorf("delegate_jobs: reconcile cancelling jobs: %w", err)
		}
		if err := r.finalizeExpiredLeases(ctx, now); err != nil {
			return nil, fmt.Errorf("delegate_jobs: finalize expired leases: %w", err)
		}
		var claimed *project.DelegateJob
		err := r.immediateTx(ctx, func(conn *sql.Conn) error {
			excluded, globalSaturated, err := saturatedScopes(ctx, conn, now, policy)
			if err != nil {
				return err
			}
			var selected *project.DelegateJob
			if !globalSaturated {
				selected, err = selectClaimCandidate(ctx, conn, now, "", excluded, policy)
				if err != nil && !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
					return err
				}
			}
			if selected == nil {
				// Only a queue that still has work is backpressure.
				queued, err := hasClaimableCandidate(ctx, conn, now)
				if err != nil {
					return err
				}
				if queued {
					return delegate_jobs.ErrCapacitySaturated
				}
				return delegate_jobs.ErrNoQueuedJob
			}
			claimed, err = claimSelectedJob(ctx, conn, selected, claimedBy, now, now.Add(leaseTTL))
			return err
		})
		if err != nil {
			if isSQLiteContention(err) {
				time.Sleep(20 * time.Millisecond)
				continue
			}
			return nil, err
		}
		if claimed != nil {
			return claimed, nil
		}
	}
}

func normalizeClaim(claimedBy string, leaseTTL time.Duration) (string, time.Duration) {
	if strings.TrimSpace(claimedBy) == "" {
		claimedBy = fmt.Sprintf("worker-%d", time.Now().Unix())
	}
	if leaseTTL <= 0 {
		leaseTTL = 30 * time.Minute
	}
	return claimedBy, leaseTTL
}

func isSQLiteContention(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "locked") || strings.Contains(message, "busy")
}

// immediateTx runs fn in a transaction holding SQLite's write lock from its
// first statement, so a read-then-write decision (the capacity count and the
// claim, or a batch snapshot and its seal) is atomic against other processes.
// Only this dedicated connection is affected.
func (r *DelegateJobRepositorySQLite) immediateTx(ctx context.Context, fn func(*sql.Conn) error) error {
	conn, err := r.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("delegate_jobs: immediate transaction connection: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("delegate_jobs: begin immediate transaction: %w", err)
	}
	committed := false
	defer func() {
		if committed {
			return
		}
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(rollbackCtx, "ROLLBACK")
	}()
	if err := fn(conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("delegate_jobs: commit immediate transaction: %w", err)
	}
	committed = true
	return nil
}

// claimScopeExclusion is one saturated scheduling scope: a whole provider
// (model empty) or one provider/model pair.
type claimScopeExclusion struct {
	provider string
	model    string
}

// saturatedScopes counts the jobs with a live lease in running or cancelling
// state (paused, finished and lease-expired jobs consume no capacity) and
// reports the provider and provider/model scopes without a free slot.
func saturatedScopes(ctx context.Context, q claimStatement, now time.Time, policy project.SchedulingPolicy) ([]claimScopeExclusion, bool, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT provider, model, COUNT(*)
		FROM delegation_jobs
		WHERE state IN ('running', 'cancelling') AND lease_expires_at > ?
		GROUP BY provider, model`, now)
	if err != nil {
		return nil, false, fmt.Errorf("delegate_jobs: count active jobs: %w", err)
	}
	defer rows.Close()
	type scopeCount struct {
		claimScopeExclusion
		count int
	}
	var counts []scopeCount
	total := 0
	for rows.Next() {
		var scope scopeCount
		if err := rows.Scan(&scope.provider, &scope.model, &scope.count); err != nil {
			return nil, false, fmt.Errorf("delegate_jobs: scan active job scope: %w", err)
		}
		total += scope.count
		counts = append(counts, scope)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("delegate_jobs: iterate active job scopes: %w", err)
	}
	if policy.GlobalSaturated(total) {
		return nil, true, nil
	}
	var excluded []claimScopeExclusion
	saturatedProviders := map[string]bool{}
	for _, scope := range counts {
		if policy.ProviderSaturated(scope.provider, scope.count) {
			saturatedProviders[scope.provider] = true
			excluded = append(excluded, claimScopeExclusion{provider: scope.provider})
		}
	}
	for _, scope := range counts {
		if scope.model != "" && !saturatedProviders[scope.provider] && policy.ModelSaturated(scope.provider, scope.model, scope.count) {
			excluded = append(excluded, claimScopeExclusion{provider: scope.provider, model: scope.model})
		}
	}
	return excluded, false, nil
}

// selectClaimCandidate reads the best claimable job under the policy at now,
// skipping the saturated scopes and providers under a durable cooldown.
func selectClaimCandidate(ctx context.Context, q claimStatement, now time.Time, excludeID string, excluded []claimScopeExclusion, policy project.SchedulingPolicy) (*project.DelegateJob, error) {
	query := `
		SELECT ` + delegateJobColumns + `
		FROM delegation_jobs
		WHERE state = 'queued' AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
		  AND (lease_expires_at IS NULL OR lease_expires_at < ?)
		  AND provider NOT IN (SELECT scope FROM delegation_provider_cooldowns WHERE until > ?)`
	args := []any{now, now, now}
	if excludeID != "" {
		query += ` AND id != ?`
		args = append(args, excludeID)
	}
	// Exclude saturated scopes without hiding the rest of the queue.
	if len(excluded) > 0 {
		parts := make([]string, 0, len(excluded))
		for _, scope := range excluded {
			if scope.model == "" {
				parts = append(parts, "provider = ?")
				args = append(args, scope.provider)
				continue
			}
			parts = append(parts, "(provider = ? AND model = ?)")
			args = append(args, scope.provider, scope.model)
		}
		query += " AND NOT (" + strings.Join(parts, " OR ") + ")"
	}
	order, orderArgs := claimOrder(policy, now)
	query += order + ` LIMIT 1`
	args = append(args, orderArgs...)

	selected, err := scanDelegateJob(q.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, delegate_jobs.ErrNoQueuedJob
		}
		return nil, fmt.Errorf("delegate_jobs: claim select: %w", err)
	}
	return selected, nil
}

// claimOrder is the deterministic claim order for the policy at now. With
// anti-starvation enabled, Jobs whose effective queue time (queued_at, with
// created_at as the legacy fallback) is at or before now-wait form the urgent
// level and go first; inside a level the order stays priority DESC, queue time
// ASC, seq ASC. Without aging the historical priority/FIFO order is untouched.
func claimOrder(policy project.SchedulingPolicy, now time.Time) (string, []any) {
	cutoff, aging := policy.StarvationCutoff(now)
	if !aging {
		return ` ORDER BY priority DESC, seq ASC`, nil
	}
	return ` ORDER BY CASE WHEN COALESCE(queued_at, created_at) <= ? THEN 0 ELSE 1 END,
		priority DESC, COALESCE(queued_at, created_at) ASC, seq ASC`, []any{cutoff}
}

// hasClaimableCandidate reports whether any queued job could be claimed now,
// regardless of capacity.
func hasClaimableCandidate(ctx context.Context, q claimStatement, now time.Time) (bool, error) {
	var one int
	err := q.QueryRowContext(ctx, `
		SELECT 1 FROM delegation_jobs
		WHERE state = 'queued' AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
		  AND (lease_expires_at IS NULL OR lease_expires_at < ?)
		LIMIT 1`, now, now).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("delegate_jobs: check claimable jobs: %w", err)
	}
	return true, nil
}

// claimSelectedJob runs the CAS for an already selected job and records its
// attempt and event on the same executor. A nil job means the CAS lost.
func claimSelectedJob(ctx context.Context, q claimStatement, selected *project.DelegateJob, claimedBy string, now, leaseExpiresAt time.Time) (*project.DelegateJob, error) {
	// Conditional UPDATE: only the worker whose UPDATE still finds the row
	// in a claimable state wins. A concurrent winner moves the row to
	// running with a fresh lease, so the loser's predicate fails. The
	// generation is the fencing token: it increments on every claim and the
	// winning worker reads it back below.
	claimed, err := scanDelegateJob(q.QueryRowContext(ctx, `
		UPDATE delegation_jobs
		SET state = 'running', claimed_by = ?, lease_expires_at = ?, next_attempt_at = NULL,
		    lease_generation = lease_generation + 1,
		    started_at = ?, heartbeat_at = ?
		WHERE id = ? AND state = ? AND lease_generation = ?
		  AND state = 'queued' AND (next_attempt_at IS NULL OR next_attempt_at <= ?)
		  AND (lease_expires_at IS NULL OR lease_expires_at < ?)
		RETURNING `+delegateJobColumns, claimedBy, leaseExpiresAt, now, now, selected.ID, selected.State, selected.LeaseGeneration, now, now))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: claim update: %w", err)
	}
	claimed.Recovered = false
	attemptID, err := project.NewDelegateAttemptID()
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: generate claim attempt id: %w", err)
	}
	attempt := project.DelegateAttempt{
		ID:              attemptID,
		JobID:           claimed.ID,
		Number:          claimed.LeaseGeneration,
		LeaseGeneration: claimed.LeaseGeneration,
		ClaimedBy:       claimedBy,
		ClaimedAt:       now,
		State:           project.DelegateAttemptClaimed,
	}
	if _, err := q.ExecContext(ctx, `INSERT INTO delegation_attempts
		(id, job_id, attempt_number, lease_generation, claimed_by, claimed_at, provider, model, state)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		attempt.ID, attempt.JobID, attempt.Number, attempt.LeaseGeneration, attempt.ClaimedBy, attempt.ClaimedAt,
		nullString(attempt.Provider), nullString(attempt.Model), attempt.State); err != nil {
		return nil, fmt.Errorf("delegate_jobs: insert claim attempt: %w", err)
	}
	claimed.AttemptID = attempt.ID
	if err := appendJobEventTx(ctx, q, claimed.ID, selected.State, project.JobEventActorWorker, project.JobEventCauseClaimed); err != nil {
		return nil, fmt.Errorf("delegate_jobs: append claim event: %w", err)
	}
	return claimed, nil
}

// claimOnce performs one compare-and-set claim. It returns the claimed job,
// or the identifier of the row it lost the race for, so the caller can retry
// with that row excluded.
//
// The candidate is read before the transaction. The CAS is the first database
// statement in the transaction, then its event is appended before commit.
func (r *DelegateJobRepositorySQLite) claimOnce(ctx context.Context, claimedBy string, leaseTTL time.Duration, excludeID string) (*project.DelegateJob, string, error) {
	now := time.Now().UTC()
	leaseExpiresAt := now.Add(leaseTTL)
	if err := r.reconcileCancellingJobs(ctx); err != nil {
		return nil, "", fmt.Errorf("delegate_jobs: reconcile cancelling jobs: %w", err)
	}
	if err := r.finalizeExpiredLeases(ctx, now); err != nil {
		return nil, "", fmt.Errorf("delegate_jobs: finalize expired leases: %w", err)
	}

	selected, err := selectClaimCandidate(ctx, r.db, now, excludeID, nil, project.SchedulingPolicy{})
	if err != nil {
		return nil, "", err
	}
	if err := project.ValidateDelegateJobTransition(project.DelegateJobState(selected.State), project.DelegateJobRunning, project.DelegateJobActorClaim); err != nil {
		return nil, "", fmt.Errorf("delegate_jobs: claim transition: %w", err)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, "", fmt.Errorf("delegate_jobs: begin claim: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	claimed, err := claimSelectedJob(ctx, tx, selected, claimedBy, now, leaseExpiresAt)
	if err != nil {
		return nil, "", err
	}
	if claimed == nil {
		return nil, selected.ID, nil
	}
	if err := tx.Commit(); err != nil {
		return nil, "", fmt.Errorf("delegate_jobs: commit claim: %w", err)
	}
	return claimed, "", nil
}

func (r *DelegateJobRepositorySQLite) StartAttempt(ctx context.Context, lease delegate_jobs.Lease, startedAt time.Time) error {
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delegate_jobs: begin attempt start: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE delegation_attempts
		SET state = 'running', started_at = ?
		WHERE id = ? AND job_id = ? AND lease_generation = ? AND claimed_by = ? AND state = 'claimed'
		  AND EXISTS (SELECT 1 FROM delegation_jobs j WHERE j.id = delegation_attempts.job_id
		    AND j.state = 'running' AND j.claimed_by = ? AND j.lease_generation = ? AND j.lease_expires_at > ?)`,
		startedAt, lease.AttemptID, lease.JobID, lease.Generation, lease.WorkerID,
		lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: start attempt: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if updated == 0 {
		return delegate_jobs.ErrLeaseLost
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delegate_jobs: commit attempt start: %w", err)
	}
	return nil
}

// Complete marks a job as done and records its lineage_id, step_id, output and finished_at.
// It only succeeds while lease still owns the job.
func (r *DelegateJobRepositorySQLite) Complete(ctx context.Context, lease delegate_jobs.Lease, lineageID string, stepID string, output string, finishedAt time.Time) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobDone, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: complete transition: %w", err)
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	err := r.mutateWithEventAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseCompleted, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptSucceeded, provider: lease.Provider, model: lease.Model, resultCode: "succeeded", lineageID: lineageID, stepID: stepID, finishedAt: finishedAt}, `
		UPDATE delegation_jobs
		SET state = 'done', lineage_id = ?, step_id = ?, output = ?, finished_at = ?
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?`,
		nullString(lineageID), nullString(stepID), nullString(output), finishedAt,
		lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: complete: %w", err)
	}
	return nil
}

// Fail marks a job as failed and records the error and finished_at.
// It only succeeds while lease still owns the job.
func (r *DelegateJobRepositorySQLite) Fail(ctx context.Context, lease delegate_jobs.Lease, errorMessage string, finishedAt time.Time) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobFailed, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: fail transition: %w", err)
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	err := r.mutateWithEventAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseWorkerFailed, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptFailed, provider: lease.Provider, model: lease.Model, resultCode: "failed", errorCode: "worker_error", finishedAt: finishedAt}, `
		UPDATE delegation_jobs
		SET state = 'failed', error = ?, finished_at = ?
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?`,
		nullString(errorMessage), finishedAt, lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: fail: %w", err)
	}
	return nil
}

func (r *DelegateJobRepositorySQLite) FailProvider(ctx context.Context, lease delegate_jobs.Lease, lineageID, code, message string, finishedAt time.Time) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobFailed, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: provider failure transition: %w", err)
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	err := r.mutateWithEventAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseProviderFailed, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptFailed, provider: lease.Provider, model: lease.Model, resultCode: code, errorCode: code, lineageID: lineageID, finishedAt: finishedAt}, `
		UPDATE delegation_jobs
		SET state = 'failed', lineage_id = ?, result_code = ?, error = ?, finished_at = ?
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?`,
		nullString(lineageID), code, message, finishedAt, lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: persist provider failure: %w", err)
	}
	return nil
}

func (r *DelegateJobRepositorySQLite) ScheduleRetry(ctx context.Context, lease delegate_jobs.Lease, decision project.DelegateRecoveryDecision, errorCode string, failedAt, nextAttemptAt time.Time) error {
	return r.ScheduleRetryWithDetail(ctx, lease, decision, errorCode, failedAt, nextAttemptAt, "")
}

// ScheduleRetryWithDetail schedules a pre-effect retry and records the
// sanitized scheduling detail on the retry event.
func (r *DelegateJobRepositorySQLite) ScheduleRetryWithDetail(ctx context.Context, lease delegate_jobs.Lease, decision project.DelegateRecoveryDecision, errorCode string, failedAt, nextAttemptAt time.Time, detail string) error {
	if !decision.Retry || decision.Class != project.DelegateRecoveryClassRetryableBeforeEffect || decision.BudgetExhausted || decision.NextRetryOrdinal == 0 {
		return delegate_jobs.ErrRetryNotAllowed
	}
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobQueued, project.DelegateJobActorRetry); err != nil {
		return fmt.Errorf("delegate_jobs: retry transition: %w", err)
	}
	if failedAt.IsZero() {
		failedAt = time.Now().UTC()
	}
	if nextAttemptAt.IsZero() || nextAttemptAt.Before(failedAt) {
		return fmt.Errorf("delegate_jobs: next_attempt_at must not precede the failed attempt")
	}
	errorCode = sanitizeAttemptCode(errorCode)
	if errorCode == "" {
		return delegate_jobs.ErrRetryNotAllowed
	}
	err := r.mutateWithEventDetailAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseRetryScheduled, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptFailed, provider: lease.Provider, model: lease.Model, resultCode: errorCode, errorCode: errorCode, finishedAt: failedAt}, detail, `
		UPDATE delegation_jobs
		SET state = 'queued', retry_count = retry_count + 1, next_attempt_at = ?, last_error_code = ?,
		    queued_at = ?, error = NULL, result_code = NULL, finished_at = NULL,
		    claimed_by = NULL, lease_expires_at = NULL, started_at = NULL, heartbeat_at = NULL
		WHERE id = ? AND claimed_by = ? AND lease_generation = ? AND state = 'running'
		  AND lease_expires_at > ? AND retry_count = ? AND retry_count + 1 < max_attempts`,
		nextAttemptAt, errorCode, nextAttemptAt, lease.JobID, lease.WorkerID, lease.Generation,
		time.Now().UTC(), decision.NextRetryOrdinal-1)
	if err != nil {
		return fmt.Errorf("delegate_jobs: schedule retry: %w", err)
	}
	return nil
}

// FailExecutionTimeout closes a fired per-attempt deadline under the worker
// lease. The terminal transition keeps the lease CAS: a Job that was already
// reclaimed, whose lease expired, or that a human moved to cancelling is not
// rewritten and no timeout event is appended. The detail is bounded and
// sanitized by the event writer.
func (r *DelegateJobRepositorySQLite) FailExecutionTimeout(ctx context.Context, lease delegate_jobs.Lease, lineageID, stepID, output, resultCode, message, detail string, finishedAt time.Time) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobFailed, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: execution timeout transition: %w", err)
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	err := r.mutateWithEventDetailAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseExecutionTimeout, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptFailed, provider: lease.Provider, model: lease.Model, resultCode: resultCode, errorCode: resultCode, lineageID: lineageID, stepID: stepID, finishedAt: finishedAt}, detail, `
		UPDATE delegation_jobs
		SET state = 'failed', result_code = ?, error = ?,
		    lineage_id = coalesce(nullif(?, ''), lineage_id),
		    step_id = coalesce(nullif(?, ''), step_id),
		    output = coalesce(nullif(?, ''), output),
		    finished_at = ?, claimed_by = NULL, lease_expires_at = NULL
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?`,
		resultCode, message, lineageID, stepID, output, finishedAt,
		lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: fail execution timeout: %w", err)
	}
	return nil
}

// SetProviderCooldown records a durable cooldown for one provider scope. It
// never shortens an existing cooldown and audits the decision on the Job feed.
func (r *DelegateJobRepositorySQLite) SetProviderCooldown(ctx context.Context, cooldown delegate_jobs.ProviderCooldown) error {
	scope := strings.TrimSpace(cooldown.Scope)
	if scope == "" {
		return fmt.Errorf("delegate_jobs: cooldown scope is required")
	}
	if cooldown.Until.IsZero() {
		return fmt.Errorf("delegate_jobs: cooldown until is required")
	}
	now := time.Now().UTC()
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("delegate_jobs: begin cooldown: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO delegation_provider_cooldowns (scope, until, reason_code, source, job_id, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(scope) DO UPDATE SET
		  until = excluded.until, reason_code = excluded.reason_code, source = excluded.source,
		  job_id = excluded.job_id, updated_at = excluded.updated_at
		WHERE excluded.until > delegation_provider_cooldowns.until`,
		scope, cooldown.Until.UTC(), nullString(cooldown.ReasonCode), nullString(cooldown.Source), nullString(cooldown.JobID), now); err != nil {
		return fmt.Errorf("delegate_jobs: set provider cooldown: %w", err)
	}
	if cooldown.JobID != "" {
		wait := cooldown.Until.Sub(now)
		if wait < 0 {
			wait = 0
		}
		detail := fmt.Sprintf(`{"scope":%q,"until_ms":%d,"reason_code":%q,"source":%q,"capped":%t}`, scope, wait.Milliseconds(), cooldown.ReasonCode, cooldown.Source, cooldown.Capped)
		if err := appendJobEventDetailTx(ctx, tx, cooldown.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseProviderCooldownSet, detail); err != nil {
			return fmt.Errorf("delegate_jobs: append cooldown event: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delegate_jobs: commit cooldown: %w", err)
	}
	return nil
}

func (r *DelegateJobRepositorySQLite) finalizeExpiredLeases(ctx context.Context, now time.Time) error {
	for {
		finalized, err := r.finalizeExpiredLease(ctx, now)
		if err != nil {
			return err
		}
		if !finalized {
			return nil
		}
	}
}

func (r *DelegateJobRepositorySQLite) finalizeExpiredLease(ctx context.Context, now time.Time) (bool, error) {
	var jobID string
	var generation int64
	err := r.db.QueryRowContext(ctx, `SELECT id, lease_generation FROM delegation_jobs
		WHERE state = 'running' AND lease_expires_at <= ? ORDER BY seq ASC LIMIT 1`, now).Scan(&jobID, &generation)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("select expired lease: %w", err)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin expired lease transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	const resultCode = "lease_expired_indeterminate"
	const message = "lease expired; provider outcome may be indeterminate"
	res, err := tx.ExecContext(ctx, `UPDATE delegation_jobs
		SET state = 'failed', result_code = ?, error = ?, finished_at = ?, claimed_by = NULL, lease_expires_at = NULL
		WHERE id = ? AND state = 'running' AND lease_generation = ? AND lease_expires_at <= ?`,
		resultCode, message, now, jobID, generation, now)
	if err != nil {
		return false, fmt.Errorf("fail expired job: %w", err)
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count expired job update: %w", err)
	}
	if changed == 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE delegation_attempts
		SET state = ?, result_code = ?, error_code = ?, finished_at = ?
		WHERE job_id = ? AND lease_generation = ? AND state IN ('claimed', 'running')`,
		string(project.DelegateAttemptLeaseLost), resultCode, resultCode, now, jobID, generation); err != nil {
		return false, fmt.Errorf("mark expired attempt indeterminate: %w", err)
	}
	if err := appendJobEventTx(ctx, tx, jobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseLeaseExpiredIndeterminate); err != nil {
		return false, fmt.Errorf("append expired lease event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit expired lease transaction: %w", err)
	}
	return true, nil
}

// ExpireClaimed expires a claimed stale job only while the caller owns its lease.
func (r *DelegateJobRepositorySQLite) ExpireClaimed(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobExpired, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: expire claimed transition: %w", err)
	}
	err := r.mutateWithEventAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseClaimedExpired, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptExpired, resultCode: "expired", errorCode: "queue_expired", finishedAt: finishedAt}, `UPDATE delegation_jobs SET state = 'expired', error = ?, finished_at = ?
		WHERE id = ? AND claimed_by = ? AND lease_generation = ? AND state = 'running' AND lease_expires_at > ?`,
		nullString(reason), finishedAt, lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: expire claimed: %w", err)
	}
	return nil
}

// Expire marks a stale queued job as expired and records the reason and finished_at.
// It is an administrative transition: it does not require a lease and only
// applies while the job is queued.
func (r *DelegateJobRepositorySQLite) Expire(ctx context.Context, id string, reason string, finishedAt time.Time) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobQueued, project.DelegateJobExpired, project.DelegateJobActorAdminExpire); err != nil {
		return fmt.Errorf("delegate_jobs: expire transition: %w", err)
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	err := r.mutateWithEvent(ctx, id, string(project.DelegateJobQueued), project.JobEventActorSystem, project.JobEventCauseQueueExpired, delegate_jobs.ErrNotFound, `
		UPDATE delegation_jobs
		SET state = 'expired', error = ?, finished_at = ?
		WHERE id = ? AND state = 'queued'`, nullString(reason), finishedAt, id)
	if err != nil {
		return fmt.Errorf("delegate_jobs: expire: %w", err)
	}
	return nil
}

// Skip marks a job as skipped and records the reason and finished_at.
// It only succeeds while lease still owns the job.
func (r *DelegateJobRepositorySQLite) Skip(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobSkipped, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: skip transition: %w", err)
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	err := r.mutateWithEventAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseSkipped, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptSkipped, provider: lease.Provider, model: lease.Model, resultCode: "skipped", finishedAt: finishedAt}, `
		UPDATE delegation_jobs
		SET state = 'skipped', error = ?, finished_at = ?
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?`,
		nullString(reason), finishedAt, lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: skip: %w", err)
	}
	return nil
}

// findExistingQueued returns the queued job with the same canonical request
// fingerprint, if any. The fingerprint covers provider, model, skills, phase
// and execution options, so two requests that only share the task text are not
// merged.
func (r *DelegateJobRepositorySQLite) findExistingQueued(ctx context.Context, requestHash, ticketID string) (*project.DelegateJob, error) {
	// Only ticket-scoped work is reconciled implicitly, as before: identical
	// independent submissions without a ticket stay separate jobs.
	if strings.TrimSpace(requestHash) == "" || strings.TrimSpace(ticketID) == "" {
		return nil, nil
	}
	row := r.db.QueryRowContext(ctx, `
		SELECT `+delegateJobColumns+`
		FROM delegation_jobs
		WHERE state = 'queued'
		  AND request_hash = ?
		ORDER BY seq ASC
		LIMIT 1`, requestHash)
	job, err := scanDelegateJob(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("delegate_jobs: find existing queued: %w", err)
	}
	return job, nil
}

// reconcileIdempotentRequest decides whether a stored job can satisfy a new
// request that reuses its idempotency key. Legacy rows cannot prove their
// original effective request, so fail closed rather than reuse them silently.
func reconcileIdempotentRequest(stored, job *project.DelegateJob) error {
	if stored == nil || job == nil {
		return delegate_jobs.ErrNotFound
	}
	if stored.RequestHash == "" || job.RequestHash == "" || stored.RequestHash != job.RequestHash {
		return delegate_jobs.ErrIdempotencyConflict
	}
	return nil
}

// Get returns the job with the given ID, or ErrNotFound.
func (r *DelegateJobRepositorySQLite) Get(ctx context.Context, id string) (*project.DelegateJob, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT `+delegateJobColumns+`
		FROM delegation_jobs
		WHERE id = ?`, id)
	job, err := scanDelegateJob(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, delegate_jobs.ErrNotFound
		}
		return nil, fmt.Errorf("delegate_jobs: get: %w", err)
	}
	return job, nil
}

// ListAttempts returns the durable attempts for a Job in claim order.
func (r *DelegateJobRepositorySQLite) ListAttempts(ctx context.Context, jobID string) ([]project.DelegateAttempt, error) {
	if _, err := r.Get(ctx, jobID); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, job_id, attempt_number, lease_generation, claimed_by,
		claimed_at, provider, model, state, started_at, finished_at, result_code, error_code, lineage_id, step_id
		FROM delegation_attempts WHERE job_id = ? ORDER BY attempt_number ASC`, jobID)
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: list attempts: %w", err)
	}
	defer rows.Close()
	var attempts []project.DelegateAttempt
	for rows.Next() {
		var attempt project.DelegateAttempt
		var provider, model, resultCode, errorCode, lineageID, stepID sql.NullString
		var startedAt, finishedAt sql.NullTime
		if err := rows.Scan(&attempt.ID, &attempt.JobID, &attempt.Number, &attempt.LeaseGeneration, &attempt.ClaimedBy,
			&attempt.ClaimedAt, &provider, &model, &attempt.State, &startedAt, &finishedAt, &resultCode, &errorCode, &lineageID, &stepID); err != nil {
			return nil, fmt.Errorf("delegate_jobs: list attempts scan: %w", err)
		}
		attempt.Provider, attempt.Model = provider.String, model.String
		attempt.ResultCode, attempt.ErrorCode = resultCode.String, errorCode.String
		attempt.LineageID, attempt.StepID = lineageID.String, stepID.String
		if startedAt.Valid {
			attempt.StartedAt = &startedAt.Time
		}
		if finishedAt.Valid {
			attempt.FinishedAt = &finishedAt.Time
		}
		attempts = append(attempts, attempt)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delegate_jobs: list attempts rows: %w", err)
	}
	return attempts, nil
}

// List returns all jobs matching an optional state filter, ordered by seq.
func (r *DelegateJobRepositorySQLite) List(ctx context.Context, kind ...string) ([]project.DelegateJob, error) {
	query := `SELECT ` + delegateJobColumns + ` FROM delegation_jobs`
	args := []any{}
	if len(kind) > 0 && strings.TrimSpace(kind[0]) != "" {
		query += " WHERE state = ?"
		args = append(args, strings.TrimSpace(kind[0]))
	}
	query += " ORDER BY seq ASC"

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: list: %w", err)
	}
	defer rows.Close()

	var jobs []project.DelegateJob
	for rows.Next() {
		job, err := scanDelegateJob(rows)
		if err != nil {
			return nil, fmt.Errorf("delegate_jobs: list scan: %w", err)
		}
		jobs = append(jobs, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delegate_jobs: list rows: %w", err)
	}
	return jobs, nil
}

// FindByIdempotencyKey searches for an existing job with the matching idempotency key.
func (r *DelegateJobRepositorySQLite) FindByIdempotencyKey(ctx context.Context, key string) (*project.DelegateJob, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, delegate_jobs.ErrNotFound
	}
	row := r.db.QueryRowContext(ctx, `
		SELECT `+delegateJobColumns+`
		FROM delegation_jobs
		WHERE idempotency_key = ?
		ORDER BY seq DESC
		LIMIT 1`, key)
	job, err := scanDelegateJob(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, delegate_jobs.ErrNotFound
		}
		return nil, fmt.Errorf("delegate_jobs: find by idempotency key: %w", err)
	}
	return job, nil
}

// PauseNeedsInput pauses a running job with a pending question, clears the lease and records question.
// It only succeeds while lease still owns the job.
func (r *DelegateJobRepositorySQLite) PauseNeedsInput(ctx context.Context, lease delegate_jobs.Lease, question string, lineageID string, stepID string) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobNeedsInput, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: pause needs input transition: %w", err)
	}
	q, err := sdomain.ParseInputQuestion(question)
	if err != nil {
		return err
	}
	stored := sdomain.InputQuestion{Question: question}
	var details any
	if q != nil {
		raw, err := json.Marshal(q)
		if err != nil {
			return err
		}
		details = string(raw)
		question = q.Question
		stored = *q
	}
	// The pause fixes the checkpoint identity, so the answer CAS can name it.
	// When the worker reports no step, the row keeps its previous one.
	effectiveStep := stepID
	if effectiveStep == "" {
		current, err := r.Get(ctx, lease.JobID)
		if err != nil {
			return fmt.Errorf("delegate_jobs: pause needs input: read current step: %w", err)
		}
		effectiveStep = current.StepID
	}
	identity, err := project.NewInputCheckpointIdentity(lease.JobID, effectiveStep, stored)
	if err != nil {
		return fmt.Errorf("delegate_jobs: pause needs input identity: %w", err)
	}
	finishedAt := time.Now().UTC()
	err = r.mutateWithEventAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseNeedsInput, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptPaused, provider: lease.Provider, model: lease.Model, resultCode: "needs_input", lineageID: lineageID, stepID: stepID, finishedAt: finishedAt}, `
  UPDATE delegation_jobs
  SET state = 'needs_input', question_details=?,user_answer=NULL,
		    question = ?,
		    checkpoint_id = ?, answer_command_id = NULL, answered_by = NULL, answered_at = NULL,
		    lineage_id = coalesce(nullif(?, ''), lineage_id),
		    step_id = coalesce(nullif(?, ''), step_id),
		    claimed_by = NULL,
		    lease_expires_at = NULL
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?`, details, nullString(question), identity.CheckpointID(), lineageID, stepID,
		lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: pause needs input: %w", err)
	}
	return nil
}

// PauseAwaitingReview pauses a job awaiting review approval, clears the lease, and records output and lineage.
// It only succeeds while lease still owns the job.
func (r *DelegateJobRepositorySQLite) PauseAwaitingReview(ctx context.Context, lease delegate_jobs.Lease, lineageID string, stepID string, output string) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobRunning, project.DelegateJobAwaitingReviewApproval, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: pause awaiting review transition: %w", err)
	}
	finishedAt := time.Now().UTC()
	err := r.mutateWithEventAndAttempt(ctx, lease.JobID, string(project.DelegateJobRunning), project.JobEventActorWorker, project.JobEventCauseAwaitingReview, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptPaused, provider: lease.Provider, model: lease.Model, resultCode: "awaiting_review_approval", lineageID: lineageID, stepID: stepID, finishedAt: finishedAt}, `
		UPDATE delegation_jobs
		SET state = 'awaiting_review_approval',
		    lineage_id = coalesce(nullif(?, ''), lineage_id),
		    step_id = coalesce(nullif(?, ''), step_id),
		    output = coalesce(nullif(?, ''), output),
		    claimed_by = NULL,
		    lease_expires_at = NULL
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?`, lineageID, stepID, output,
		lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("delegate_jobs: pause awaiting review: %w", err)
	}
	return nil
}

// ResolveSuspendedJob applies the outcome of a resumed review to a suspended
// job. It is an administrative transition guarded by the expected state, not by
// a lease: only a job waiting for input or review approval, with no live lease,
// can be resolved.
func (r *DelegateJobRepositorySQLite) ResolveSuspendedJob(ctx context.Context, id, lineageID, stepID, output string, awaitingReview bool) error {
	target := project.DelegateJobDone
	var finishedAt any = time.Now().UTC()
	if awaitingReview {
		target = project.DelegateJobAwaitingReviewApproval
		finishedAt = nil
	}
	for _, from := range []project.DelegateJobState{project.DelegateJobNeedsInput, project.DelegateJobAwaitingReviewApproval} {
		if err := project.ValidateDelegateJobTransition(from, target, project.DelegateJobActorAdminResolve); err != nil {
			return fmt.Errorf("delegate_jobs: resolve suspended transition: %w", err)
		}
	}
	state := string(target)
	for _, from := range []string{string(project.DelegateJobNeedsInput), string(project.DelegateJobAwaitingReviewApproval)} {
		err := r.mutateWithEvent(ctx, id, from, project.JobEventActorAdmin, project.JobEventCauseSuspendedJobResolved, delegate_jobs.ErrNotFound, `
		UPDATE delegation_jobs
		SET state = ?,
		    lineage_id = coalesce(nullif(?, ''), lineage_id),
		    step_id = coalesce(nullif(?, ''), step_id),
		    output = coalesce(nullif(?, ''), output),
		    finished_at = ?,
		    claimed_by = NULL,
		    lease_expires_at = NULL
		WHERE id = ? AND state = ? AND lease_expires_at IS NULL`, state, lineageID, stepID, output, finishedAt, id, from)
		if err == nil {
			return nil
		}
		if !errors.Is(err, delegate_jobs.ErrNotFound) {
			return fmt.Errorf("delegate_jobs: resolve suspended job: %w", err)
		}
	}
	return delegate_jobs.ErrNotFound
}

// ResumeWithAnswer is the pre-checkpoint port kept for callers of the old
// interface. It answers through the same idempotent checkpoint path and keeps
// the legacy not-found outcome for a checkpoint it can no longer apply.
func (r *DelegateJobRepositorySQLite) ResumeWithAnswer(ctx context.Context, id string, answer string) error {
	err := delegate_jobs.AnswerCheckpoint(ctx, r, delegate_jobs.AnswerInput{
		JobID: id, Answer: answer, Surface: project.AnswerSurfaceCLI,
	}, delegate_jobs.OSAccount())
	switch {
	case err == nil, errors.Is(err, delegate_jobs.ErrAlreadyAnswered):
		return nil
	case errors.Is(err, delegate_jobs.ErrCheckpointObsolete):
		return delegate_jobs.ErrNotFound
	default:
		return err
	}
}

// Heartbeat renews the lease on a running job.
// It only succeeds while lease still owns the job and has not expired.
func (r *DelegateJobRepositorySQLite) Heartbeat(ctx context.Context, lease delegate_jobs.Lease, leaseExpiresAt time.Time) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE delegation_jobs
		SET lease_expires_at = ?, heartbeat_at = ?
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?
		  AND EXISTS (SELECT 1 FROM delegation_attempts a WHERE a.id = ? AND a.job_id = delegation_jobs.id AND a.lease_generation = delegation_jobs.lease_generation)`,
		leaseExpiresAt, time.Now().UTC(), lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC(), lease.AttemptID)
	if err != nil {
		return fmt.Errorf("delegate_jobs: heartbeat: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delegate_jobs: heartbeat rows: %w", err)
	}
	if n == 0 {
		var state string
		err := r.db.QueryRowContext(ctx, `SELECT state FROM delegation_jobs j
			WHERE j.id = ? AND j.claimed_by = ? AND j.lease_generation = ?
			  AND EXISTS (SELECT 1 FROM delegation_attempts a WHERE a.id = ? AND a.job_id = j.id AND a.lease_generation = j.lease_generation)`,
			lease.JobID, lease.WorkerID, lease.Generation, lease.AttemptID).Scan(&state)
		if errors.Is(err, sql.ErrNoRows) {
			return delegate_jobs.ErrLeaseLost
		}
		if err != nil {
			return fmt.Errorf("delegate_jobs: heartbeat state: %w", err)
		}
		if state == string(project.DelegateJobCancelling) {
			return delegate_jobs.ErrCancellationRequested
		}
		return delegate_jobs.ErrLeaseLost
	}
	return nil
}

// RequestCancellation persists cancellation without starting or signaling a process from the CLI.
// The reason is stored once: a repeated request never overwrites the first motive.
func (r *DelegateJobRepositorySQLite) RequestCancellation(ctx context.Context, id, reason string) (delegate_jobs.Cancellation, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return delegate_jobs.Cancellation{}, fmt.Errorf("delegate_jobs: job id is required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return delegate_jobs.Cancellation{}, fmt.Errorf("delegate_jobs: begin cancellation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := r.requestCancellationTx(ctx, tx, id, reason)
	if err != nil {
		return delegate_jobs.Cancellation{}, err
	}
	if !result.Changed {
		return result, nil
	}
	if err := tx.Commit(); err != nil {
		return delegate_jobs.Cancellation{}, fmt.Errorf("delegate_jobs: commit cancellation: %w", err)
	}
	return result, nil
}

// requestCancellationTx applies the per-Job cancellation compare-and-set inside
// tx: queued becomes cancelled, a running Job with a live lease and matching
// Attempt becomes cancelling, and a paused Job without a live lease becomes
// cancelled with an audited event. Terminal or unleased Jobs are reported
// unchanged as Cancellation or ErrNotCancelable; the caller owns the commit, so
// a group or cascade can apply the same CAS to every member.
func (r *DelegateJobRepositorySQLite) requestCancellationTx(ctx context.Context, tx *sql.Tx, id, reason string) (delegate_jobs.Cancellation, error) {
	for _, transition := range []struct{ from, to project.DelegateJobState }{
		{project.DelegateJobQueued, project.DelegateJobCancelled},
		{project.DelegateJobRunning, project.DelegateJobCancelling},
		{project.DelegateJobNeedsInput, project.DelegateJobCancelled},
		{project.DelegateJobAwaitingReviewApproval, project.DelegateJobCancelled},
	} {
		if err := project.ValidateDelegateJobTransition(transition.from, transition.to, project.DelegateJobActorHumanCancel); err != nil {
			return delegate_jobs.Cancellation{}, fmt.Errorf("delegate_jobs: %s cancellation transition: %w", transition.from, err)
		}
	}
	result := delegate_jobs.Cancellation{}
	now := time.Now().UTC()
	fromState := ""
	changed, err := tx.ExecContext(ctx, `UPDATE delegation_jobs
		SET state = 'cancelled', result_code = 'cancelled', finished_at = ?,
		    cancel_reason = COALESCE(cancel_reason, ?),
		    next_attempt_at = NULL, last_error_code = NULL,
		    claimed_by = NULL, lease_expires_at = NULL
		WHERE id = ? AND state = 'queued'`, now, nullString(reason), id)
	if err != nil {
		return result, fmt.Errorf("delegate_jobs: cancel queued job: %w", err)
	}
	n, err := changed.RowsAffected()
	if err != nil {
		return result, fmt.Errorf("delegate_jobs: cancel queued rows: %w", err)
	}
	if n > 0 {
		fromState = string(project.DelegateJobQueued)
		result.State = project.DelegateJobCancelled
		result.CancelReason = reason
	} else {
		changed, err = tx.ExecContext(ctx, `UPDATE delegation_jobs SET state = 'cancelling',
			cancel_reason = COALESCE(cancel_reason, ?)
			WHERE id = ? AND state = 'running' AND lease_expires_at > ?
			  AND EXISTS (SELECT 1 FROM delegation_attempts a WHERE a.job_id = delegation_jobs.id AND a.lease_generation = delegation_jobs.lease_generation)`, nullString(reason), id, now)
		if err != nil {
			return result, fmt.Errorf("delegate_jobs: request running cancellation: %w", err)
		}
		n, err = changed.RowsAffected()
		if err != nil {
			return result, fmt.Errorf("delegate_jobs: request running cancellation rows: %w", err)
		}
		if n > 0 {
			fromState = string(project.DelegateJobRunning)
			result.State = project.DelegateJobCancelling
			result.CancelReason = reason
			if err := tx.QueryRowContext(ctx, `SELECT a.id, j.lease_generation FROM delegation_jobs j
				JOIN delegation_attempts a ON a.job_id = j.id AND a.lease_generation = j.lease_generation
				WHERE j.id = ?`, id).Scan(&result.AttemptID, &result.LeaseGeneration); err != nil {
				return result, fmt.Errorf("delegate_jobs: read cancellation attempt: %w", err)
			}
		} else {
			var state string
			var leaseExpires sql.NullTime
			if err := tx.QueryRowContext(ctx, `SELECT state, lease_generation, lease_expires_at, COALESCE(cancel_reason, '') FROM delegation_jobs WHERE id = ?`, id).
				Scan(&state, &result.LeaseGeneration, &leaseExpires, &result.CancelReason); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return result, delegate_jobs.ErrNotFound
				}
				return result, fmt.Errorf("delegate_jobs: read cancellation state: %w", err)
			}
			result.State = project.DelegateJobState(state)
			switch {
			case (result.State == project.DelegateJobNeedsInput || result.State == project.DelegateJobAwaitingReviewApproval) && !leaseExpires.Valid:
				fromState = state
				paused, err := tx.ExecContext(ctx, `UPDATE delegation_jobs
					SET state = 'cancelled', result_code = 'cancelled', finished_at = ?,
					    cancel_reason = COALESCE(cancel_reason, ?),
					    next_attempt_at = NULL, last_error_code = NULL,
					    claimed_by = NULL, lease_expires_at = NULL
					WHERE id = ? AND state = ? AND lease_expires_at IS NULL`, now, nullString(reason), id, state)
				if err != nil {
					return result, fmt.Errorf("delegate_jobs: cancel paused job: %w", err)
				}
				n, err := paused.RowsAffected()
				if err != nil {
					return result, fmt.Errorf("delegate_jobs: cancel paused rows: %w", err)
				}
				if n == 0 {
					return result, fmt.Errorf("%w: job is %s", delegate_jobs.ErrNotCancelable, state)
				}
				result.State = project.DelegateJobCancelled
				result.CancelReason = reason
			case result.State == project.DelegateJobCancelling:
				if err := tx.QueryRowContext(ctx, `SELECT id FROM delegation_attempts WHERE job_id = ? AND lease_generation = ?`, id, result.LeaseGeneration).Scan(&result.AttemptID); err != nil {
					return result, fmt.Errorf("delegate_jobs: read pending cancellation attempt: %w", err)
				}
				return result, nil
			case result.State == project.DelegateJobCancelled:
				return result, nil
			default:
				return result, fmt.Errorf("%w: job is %s", delegate_jobs.ErrNotCancelable, state)
			}
		}
	}
	if err := appendJobEventTx(ctx, tx, id, fromState, project.JobEventActorHuman, project.JobEventCauseCancellationRequested); err != nil {
		return result, fmt.Errorf("delegate_jobs: append cancellation event: %w", err)
	}
	result.Changed = true
	return result, nil
}

// ConfirmCancellation is called only after the managed executor has returned.
func (r *DelegateJobRepositorySQLite) ConfirmCancellation(ctx context.Context, lease delegate_jobs.Lease, lineageID, stepID, output string, finishedAt time.Time) error {
	if err := project.ValidateDelegateJobTransition(project.DelegateJobCancelling, project.DelegateJobCancelled, project.DelegateJobActorWorkerLease); err != nil {
		return fmt.Errorf("delegate_jobs: confirm cancellation transition: %w", err)
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}
	err := r.mutateWithEventAndAttempt(ctx, lease.JobID, string(project.DelegateJobCancelling), project.JobEventActorWorker, project.JobEventCauseCancellationConfirmed, delegate_jobs.ErrLeaseLost,
		&delegateAttemptUpdate{lease: lease, state: project.DelegateAttemptCancelled, provider: lease.Provider, model: lease.Model, resultCode: "cancelled", lineageID: lineageID, stepID: stepID, finishedAt: finishedAt}, `
		UPDATE delegation_jobs
		SET state = 'cancelled',
		    result_code = 'cancelled',
		    lineage_id = coalesce(nullif(?, ''), lineage_id),
		    step_id = coalesce(nullif(?, ''), step_id),
		    output = coalesce(nullif(?, ''), output),
		    finished_at = ?,
		    claimed_by = NULL,
		    lease_expires_at = NULL
		WHERE id = ? AND state = 'cancelling' AND claimed_by = ? AND lease_generation = ?
		  AND EXISTS (SELECT 1 FROM delegation_attempts a WHERE a.id = ? AND a.job_id = delegation_jobs.id AND a.lease_generation = delegation_jobs.lease_generation)`,
		lineageID, stepID, output, finishedAt, lease.JobID, lease.WorkerID, lease.Generation, lease.AttemptID)
	if err != nil {
		return fmt.Errorf("delegate_jobs: confirm cancellation: %w", err)
	}
	return nil
}

// reconcileCancellingJobs repairs, from evidence only, Jobs left in
// cancelling whose current Attempt already ended as cancelled. It runs before a
// claim so a crashed worker cannot keep a Job non-claimable forever; a Job
// whose stop cannot be proven stays pending for an explicit force.
func (r *DelegateJobRepositorySQLite) reconcileCancellingJobs(ctx context.Context) error {
	for {
		var jobID string
		err := r.db.QueryRowContext(ctx, `
			SELECT j.id FROM delegation_jobs j
			JOIN delegation_attempts a ON a.job_id = j.id AND a.lease_generation = j.lease_generation
			WHERE j.state = 'cancelling' AND a.state = 'cancelled'
			ORDER BY j.seq ASC LIMIT 1`).Scan(&jobID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("select reconcilable cancellation: %w", err)
		}
		if _, err := r.reconcileCancellationJob(ctx, jobID, false); err != nil {
			return err
		}
	}
}

// ReconcileCancellation resolves one Job left in cancelling. The default only
// repairs with evidence: only a cancelled Attempt proves the managed process
// stopped. A failed or lease-lost attempt is reported without inventing a
// result. With force, an unconfirmed stop is closed as
// failed/cancellation_indeterminate; it is never reported cancelled.
func (r *DelegateJobRepositorySQLite) ReconcileCancellation(ctx context.Context, id string, force bool) (delegate_jobs.CancellationReconciliation, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return delegate_jobs.CancellationReconciliation{}, fmt.Errorf("delegate_jobs: job id is required")
	}
	job, err := r.Get(ctx, id)
	if err != nil {
		return delegate_jobs.CancellationReconciliation{}, err
	}
	result := delegate_jobs.CancellationReconciliation{JobID: id, State: project.DelegateJobState(job.State), ResultCode: job.ResultCode, CancelReason: job.CancelReason}
	switch {
	case result.State == project.DelegateJobCancelled:
		result.Message = "cancellation already confirmed"
		return result, nil
	case result.State == project.DelegateJobFailed && result.ResultCode == cancellationIndeterminateCode:
		result.Message = "cancellation already closed as indeterminate"
		return result, nil
	case result.State != project.DelegateJobCancelling:
		return result, fmt.Errorf("%w: job is %s", delegate_jobs.ErrNotCancelable, job.State)
	}
	var attemptState string
	err = r.db.QueryRowContext(ctx, `SELECT state FROM delegation_attempts WHERE job_id = ? AND lease_generation = ?`, id, job.LeaseGeneration).Scan(&attemptState)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, fmt.Errorf("delegate_jobs: read current attempt: %w", err)
	}
	result.AttemptState = project.DelegateAttemptState(attemptState)
	if attemptState == string(project.DelegateAttemptCancelled) {
		changed, err := r.reconcileCancellationJob(ctx, id, false)
		if err != nil {
			return result, err
		}
		if changed {
			result.State, result.ResultCode, result.Changed = project.DelegateJobCancelled, "cancelled", true
			result.Message = "attempt was already cancelled; job repaired"
		} else {
			if stored, getErr := r.Get(ctx, id); getErr == nil {
				result.State, result.ResultCode = project.DelegateJobState(stored.State), stored.ResultCode
			}
			result.Message = "cancellation already confirmed"
		}
		return result, nil
	}
	if !force {
		if attemptState == "" {
			attemptState = "missing"
		}
		result.Message = fmt.Sprintf("attempt is %s; the stop is not proven, use --force-indeterminate only if the process is known stopped", attemptState)
		return result, nil
	}
	changed, err := r.reconcileCancellationJob(ctx, id, true)
	if err != nil {
		return result, err
	}
	result.Forced = true
	result.Message = cancellationIndeterminateMessage
	if changed {
		result.State, result.ResultCode, result.Changed = project.DelegateJobFailed, cancellationIndeterminateCode, true
	} else {
		if stored, getErr := r.Get(ctx, id); getErr == nil {
			result.State, result.ResultCode = project.DelegateJobState(stored.State), stored.ResultCode
		}
		result.Message = "cancellation already resolved"
	}
	return result, nil
}

// reconcileCancellationJob closes one Job left in cancelling. Without force it
// only applies while the current Attempt is cancelled, so the repair is
// evidence checked atomically; with force it records the explicit
// indeterminate result.
func (r *DelegateJobRepositorySQLite) reconcileCancellationJob(ctx context.Context, jobID string, force bool) (bool, error) {
	target := project.DelegateJobCancelled
	if force {
		target = project.DelegateJobFailed
	}
	if err := project.ValidateDelegateJobTransition(project.DelegateJobCancelling, target, project.DelegateJobActorAdminReconcile); err != nil {
		return false, fmt.Errorf("delegate_jobs: reconcile cancellation transition: %w", err)
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("delegate_jobs: begin cancellation reconciliation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := time.Now().UTC()
	var res sql.Result
	if force {
		res, err = tx.ExecContext(ctx, `UPDATE delegation_jobs
			SET state = 'failed', result_code = ?, error = ?, finished_at = ?,
			    claimed_by = NULL, lease_expires_at = NULL
			WHERE id = ? AND state = 'cancelling'`,
			cancellationIndeterminateCode, cancellationIndeterminateMessage, now, jobID)
	} else {
		res, err = tx.ExecContext(ctx, `UPDATE delegation_jobs
			SET state = 'cancelled', result_code = 'cancelled', finished_at = ?,
			    claimed_by = NULL, lease_expires_at = NULL
			WHERE id = ? AND state = 'cancelling'
			  AND EXISTS (SELECT 1 FROM delegation_attempts a
			    WHERE a.job_id = delegation_jobs.id AND a.lease_generation = delegation_jobs.lease_generation
			      AND a.state = 'cancelled')`, now, jobID)
	}
	if err != nil {
		return false, fmt.Errorf("delegate_jobs: reconcile cancellation: %w", err)
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if changed == 0 {
		return false, nil
	}
	cause := project.JobEventCauseCancellationReconciled
	if force {
		cause = project.JobEventCauseCancellationIndeterminate
	}
	if err := appendJobEventTx(ctx, tx, jobID, string(project.DelegateJobCancelling), project.JobEventActorAdmin, cause); err != nil {
		return false, fmt.Errorf("delegate_jobs: append reconciliation event: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("delegate_jobs: commit cancellation reconciliation: %w", err)
	}
	return true, nil
}

// VerifyLease checks that a caller still owns an unexpired running lease without renewing it.
func (r *DelegateJobRepositorySQLite) VerifyLease(ctx context.Context, lease delegate_jobs.Lease) error {
	var owned int
	err := r.db.QueryRowContext(ctx, `SELECT 1 FROM delegation_jobs
		WHERE id = ? AND claimed_by = ? AND lease_generation = ?
		  AND state = 'running' AND lease_expires_at > ?
		  AND EXISTS (SELECT 1 FROM delegation_attempts a WHERE a.id = ? AND a.job_id = delegation_jobs.id AND a.lease_generation = delegation_jobs.lease_generation)`,
		lease.JobID, lease.WorkerID, lease.Generation, time.Now().UTC(), lease.AttemptID).Scan(&owned)
	if errors.Is(err, sql.ErrNoRows) {
		return delegate_jobs.ErrLeaseLost
	}
	if err != nil {
		return fmt.Errorf("delegate_jobs: verify lease: %w", err)
	}
	return nil
}

// LastHeartbeat returns the last successful heartbeat of a job.
// Zero time means no heartbeat was recorded.
func (r *DelegateJobRepositorySQLite) LastHeartbeat(ctx context.Context, id string) (time.Time, error) {
	var heartbeat sql.NullTime
	err := r.db.QueryRowContext(ctx, `SELECT heartbeat_at FROM delegation_jobs WHERE id = ?`, id).Scan(&heartbeat)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, delegate_jobs.ErrNotFound
		}
		return time.Time{}, fmt.Errorf("delegate_jobs: last_heartbeat: %w", err)
	}
	if !heartbeat.Valid {
		return time.Time{}, nil
	}
	return heartbeat.Time, nil
}
