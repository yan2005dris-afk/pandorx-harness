package jobs

import (
	"context"
	"errors"
	"strings"
	"time"
)

// DefaultQueuedTTL is the default maximum age for an unhandled job in queued state.
const DefaultQueuedTTL = 30 * time.Minute

// ErrLeaseVerificationUnavailable means the repository cannot check lease ownership.
var ErrLeaseVerificationUnavailable = errors.New("delegate_jobs: lease verification unavailable")

// ErrAttemptLifecycleUnavailable means the repository cannot record an attempt start.
var ErrAttemptLifecycleUnavailable = errors.New("delegate_jobs: attempt lifecycle unavailable")

// ErrAttemptQueryUnavailable means the repository cannot read attempt history.
var ErrAttemptQueryUnavailable = errors.New("delegate_jobs: attempt query unavailable")

// ErrStatsUnavailable means the repository cannot project Job metrics.
var ErrStatsUnavailable = errors.New("delegate_jobs: job stats unavailable")

// LeaseVerifier checks that a caller still owns an unexpired lease without renewing it.
type LeaseVerifier interface {
	VerifyLease(ctx context.Context, lease Lease) error
}

// Service orchestrates delegation job operations: enqueue, claim, complete, fail,
// heartbeat, and list. It validates the input and assigns the seq for enqueued
// jobs.
type Service struct {
	repository JobRepository
	queueTTL   time.Duration
	scheduling SchedulingPolicy
}

// NewService wires the service to a repository with DefaultQueuedTTL.
func NewService(repository JobRepository) *Service {
	return &Service{
		repository: repository,
		queueTTL:   DefaultQueuedTTL,
	}
}

// WithQueueTTL configures the expiration TTL for queued jobs (0 disables expiration).
func (s *Service) WithQueueTTL(ttl time.Duration) *Service {
	s.queueTTL = ttl
	return s
}

// WithSchedulingPolicy configures the shared scheduling rules (capacity limits
// and anti-starvation) applied by Claim. The zero policy keeps the historical
// claim.
func (s *Service) WithSchedulingPolicy(policy SchedulingPolicy) *Service {
	s.scheduling = policy
	return s
}

// Enqueue writes a new job row before the tool responds, so a work enqueued
// survives the death of the client. It assigns the next sequence number.
func (s *Service) Enqueue(ctx context.Context, job *DelegateJob) error {
	if job == nil {
		return errors.New("delegate_jobs: job is nil")
	}
	now := time.Now().UTC()
	if job.CreatedAt.IsZero() {
		job.CreatedAt = now
	}
	if job.State == "" {
		job.State = string(DelegateJobQueued)
	}
	if err := ValidateDelegateJobPriority(job.Priority); err != nil {
		return err
	}
	if err := ValidateExecutionTimeout(job.ExecutionTimeoutMS); err != nil {
		return err
	}
	if err := job.ExecutionBudget().Validate(); err != nil {
		return err
	}
	if job.QueuedAt.IsZero() && job.State == string(DelegateJobQueued) {
		job.QueuedAt = now
	}
	return s.repository.Enqueue(ctx, job)
}

// Claim atomically claims a queued job whose lease is empty or expired, marks it
// running with claimed_by and lease_expires_at, and returns it.
// If a claimed job is older than queueTTL, it is marked expired and the next
// claimable job is claimed without invoking any LLM provider. A Job resumed by
// an applied human answer is never expired by the queue TTL: the answer waits
// until a worker consumes it, and discarding it requires an explicit
// cancellation.
//
// When a scheduling policy with shared rules (capacity limits or priority
// aging) is configured and the repository supports scheduled claims, the claim
// applies them across every worker in the database; otherwise it keeps the
// historical behavior.
func (s *Service) Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*DelegateJob, error) {
	for {
		job, err := s.claim(ctx, claimedBy, leaseTTL)
		if err != nil {
			return nil, err
		}
		if job == nil {
			return nil, nil
		}
		now := time.Now().UTC()
		// The queue TTL measures the wait since the job last entered the
		// queue, not since it was created: a job resumed after a human answer
		// gets a fresh wait window. Legacy rows without queued_at fall back to
		// created_at.
		//
		// A Job whose last queue entry is an applied human answer is exempt
		// while that answer is pending consumption (A32.3, R3 of the A32
		// audit): the claim above consumed the durable marker and exposed it
		// as ResumedFromAnswer, so the answer waits for a worker instead of
		// being discarded. Only an explicit cancellation discards it. Retries
		// and Jobs nobody answered keep the TTL.
		queuedAt := job.QueuedAt
		if queuedAt.IsZero() {
			queuedAt = job.CreatedAt
		}
		if !job.ResumedFromAnswer && s.queueTTL > 0 && !queuedAt.IsZero() && now.Sub(queuedAt) > s.queueTTL {
			lease := Lease{JobID: job.ID, WorkerID: job.ClaimedBy, Generation: job.LeaseGeneration, AttemptID: job.AttemptID}
			if err := s.repository.ExpireClaimed(ctx, lease, "job expired in queue", now); err != nil {
				return nil, err
			}
			continue
		}
		return job, nil
	}
}

// claim selects the claim path for the configured scheduling policy. A
// repository with the optional scheduled capability applies the shared rules
// (capacity, anti-starvation and provider cooldowns) over every worker;
// fakes and other adapters keep the historical claim.
func (s *Service) claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*DelegateJob, error) {
	if scheduled, ok := s.repository.(ScheduledClaimRepository); ok {
		return scheduled.ClaimScheduled(ctx, claimedBy, leaseTTL, s.scheduling)
	}
	return s.repository.Claim(ctx, claimedBy, leaseTTL)
}

// StartAttempt records that the worker entered execution for this accepted claim.
func (s *Service) StartAttempt(ctx context.Context, lease Lease, startedAt time.Time) error {
	repository, ok := s.repository.(AttemptLifecycleRepository)
	if !ok {
		return ErrAttemptLifecycleUnavailable
	}
	return repository.StartAttempt(ctx, lease, startedAt)
}

// ListAttempts returns a Job's execution history in accepted-claim order.
func (s *Service) ListAttempts(ctx context.Context, jobID string) ([]DelegateAttempt, error) {
	repository, ok := s.repository.(AttemptQueryRepository)
	if !ok {
		return nil, ErrAttemptQueryUnavailable
	}
	return repository.ListAttempts(ctx, jobID)
}

// ReadJobStats projects one Job's metrics from durable history.
func (s *Service) ReadJobStats(ctx context.Context, jobID string) (JobStats, error) {
	reader, ok := s.repository.(StatsReader)
	if !ok {
		return JobStats{}, ErrStatsUnavailable
	}
	return reader.ReadJobStats(ctx, jobID)
}

// Complete marks a job as done and records its lineage_id, step_id, output and
// finished_at. It only succeeds while lease still owns the job.
func (s *Service) Complete(ctx context.Context, lease Lease, lineageID string, stepID string, output string, finishedAt time.Time) error {
	return s.repository.Complete(ctx, lease, lineageID, stepID, output, finishedAt)
}

// PauseNeedsInput pauses a running job with a pending question, clears the lease and records question.
func (s *Service) PauseNeedsInput(ctx context.Context, lease Lease, question string, lineageID string, stepID string) error {
	return s.repository.PauseNeedsInput(ctx, lease, question, lineageID, stepID)
}

// PauseAwaitingReview pauses a job awaiting review approval, clears the lease, and records output and lineage.
func (s *Service) PauseAwaitingReview(ctx context.Context, lease Lease, lineageID string, stepID string, output string) error {
	return s.repository.PauseAwaitingReview(ctx, lease, lineageID, stepID, output)
}

// ResolveSuspendedJob applies the outcome of a resumed review to a suspended job.
func (s *Service) ResolveSuspendedJob(ctx context.Context, id, lineageID, stepID, output string, awaitingReview bool) error {
	return s.repository.ResolveSuspendedJob(ctx, id, lineageID, stepID, output, awaitingReview)
}

// ResumeWithAnswer transitions a job paused in needs_input to queued, attaching the user answer.
func (s *Service) ResumeWithAnswer(ctx context.Context, id string, answer string) error {
	return s.repository.ResumeWithAnswer(ctx, id, answer)
}

// FindByIdempotencyKey looks up a job by its client-supplied idempotency key.
func (s *Service) FindByIdempotencyKey(ctx context.Context, key string) (*DelegateJob, error) {
	return s.repository.FindByIdempotencyKey(ctx, key)
}

// Fail marks a job as failed and records the error and finished_at.
func (s *Service) Fail(ctx context.Context, lease Lease, errorMessage string, finishedAt time.Time) error {
	return s.repository.Fail(ctx, lease, errorMessage, finishedAt)
}

// FailProvider stores the provider failure before it is reported to watchers.
func (s *Service) FailProvider(ctx context.Context, lease Lease, lineageID, code, message string, finishedAt time.Time) error {
	return s.repository.FailProvider(ctx, lease, lineageID, code, message, finishedAt)
}

// ScheduleRetry atomically returns a safely retryable execution to the queue.
func (s *Service) ScheduleRetry(ctx context.Context, lease Lease, decision DelegateRecoveryDecision, errorCode string, failedAt, nextAttemptAt time.Time) error {
	repository, ok := s.repository.(RetrySchedulerRepository)
	if !ok {
		return ErrRetryUnavailable
	}
	return repository.ScheduleRetry(ctx, lease, decision, errorCode, failedAt, nextAttemptAt)
}

// ScheduleRetryWithDetail records the sanitized decision detail on the event.
func (s *Service) ScheduleRetryWithDetail(ctx context.Context, lease Lease, decision DelegateRecoveryDecision, errorCode string, failedAt, nextAttemptAt time.Time, detail string) error {
	if detailed, ok := s.repository.(DetailedRetrySchedulerRepository); ok {
		return detailed.ScheduleRetryWithDetail(ctx, lease, decision, errorCode, failedAt, nextAttemptAt, detail)
	}
	return s.ScheduleRetry(ctx, lease, decision, errorCode, failedAt, nextAttemptAt)
}

// SetProviderCooldown records a durable cooldown shared by every worker.
func (s *Service) SetProviderCooldown(ctx context.Context, cooldown ProviderCooldown) error {
	repository, ok := s.repository.(ProviderCooldownRepository)
	if !ok {
		return ErrCooldownUnavailable
	}
	return repository.SetProviderCooldown(ctx, cooldown)
}

// FailExecutionTimeout closes a fired per-attempt deadline with its typed
// result under the worker lease. The repository decides whether the lease (or
// a pending cancellation) still allows the write.
func (s *Service) FailExecutionTimeout(ctx context.Context, lease Lease, lineageID, stepID, output, resultCode, message, detail string, finishedAt time.Time) error {
	repository, ok := s.repository.(ExecutionTimeoutRepository)
	if !ok {
		return ErrExecutionTimeoutUnavailable
	}
	return repository.FailExecutionTimeout(ctx, lease, lineageID, stepID, output, resultCode, message, detail, finishedAt)
}

// Expire marks a stale queued job as expired and records the reason and finished_at.
func (s *Service) Expire(ctx context.Context, id string, reason string, finishedAt time.Time) error {
	return s.repository.Expire(ctx, id, reason, finishedAt)
}

// Skip marks a job as skipped and records the reason and finished_at.
func (s *Service) Skip(ctx context.Context, lease Lease, reason string, finishedAt time.Time) error {
	return s.repository.Skip(ctx, lease, reason, finishedAt)
}

// Get returns the job with the given ID, or not found.
func (s *Service) Get(ctx context.Context, id string) (*DelegateJob, error) {
	return s.repository.Get(ctx, id)
}

// List returns all jobs matching a filter, ordered by seq.
func (s *Service) List(ctx context.Context, kind ...string) ([]DelegateJob, error) {
	return s.repository.List(ctx, kind...)
}

// Heartbeat updates the lease on a claimed job.
func (s *Service) Heartbeat(ctx context.Context, lease Lease, leaseExpiresAt time.Time) error {
	return s.repository.Heartbeat(ctx, lease, leaseExpiresAt)
}

// RequestCancellation persists a cancellation request for one job. The
// optional motive is sanitized (controls removed, bounded, credentials
// redacted) and stored with a fixed code; a repeated request keeps the first.
func (s *Service) RequestCancellation(ctx context.Context, id, reason string) (Cancellation, error) {
	repository, ok := s.repository.(CancellationRepository)
	if !ok {
		return Cancellation{}, ErrCancellationUnavailable
	}
	return repository.RequestCancellation(ctx, id, formatHumanCancelReason(reason))
}

// RequestGroupCancellation cancels every cancelable member of a group and
// returns one result per member. The fixed motive code stays
// "human_requested": it identifies who asked (a human) while the group scope is
// already carried by the target and the per-member result; WU2's sanitizer
// bounds and redacts the free text once before any member stores it.
func (s *Service) RequestGroupCancellation(ctx context.Context, groupID, reason string) (GroupCancellation, error) {
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return GroupCancellation{}, errors.New("delegate_jobs: group id is required")
	}
	repository, ok := s.repository.(GroupCancellationRepository)
	if !ok {
		return GroupCancellation{}, ErrCancellationUnavailable
	}
	return repository.RequestGroupCancellation(ctx, groupID, formatHumanCancelReason(reason))
}

// RequestCascadeCancellation cancels a Job and every dispatched descendant,
// target first, and returns one result per visited Job. The tree is rebuilt
// from existing child decisions and group membership; no new work is launched.
// Repeating the call recovers anything a partial run left pending.
func (s *Service) RequestCascadeCancellation(ctx context.Context, rootID, reason string) (CascadeCancellation, error) {
	rootID = strings.TrimSpace(rootID)
	if rootID == "" {
		return CascadeCancellation{}, errors.New("delegate_jobs: job id is required")
	}
	repository, ok := s.repository.(CascadeCancellationRepository)
	if !ok {
		return CascadeCancellation{}, ErrCancellationUnavailable
	}
	return repository.RequestCascadeCancellation(ctx, rootID, formatHumanCancelReason(reason))
}

// ConfirmCancellation records cancellation after the executor has returned.
func (s *Service) ConfirmCancellation(ctx context.Context, lease Lease, lineageID, stepID, output string, finishedAt time.Time) error {
	repository, ok := s.repository.(CancellationRepository)
	if !ok {
		return ErrCancellationUnavailable
	}
	return repository.ConfirmCancellation(ctx, lease, lineageID, stepID, output, finishedAt)
}

// ReconcileCancellation resolves a Job left in cancelling. By default it only
// repairs the Job when the current Attempt proves how it ended; force closes
// an unconfirmable stop as failed/cancellation_indeterminate.
func (s *Service) ReconcileCancellation(ctx context.Context, id string, force bool) (CancellationReconciliation, error) {
	repository, ok := s.repository.(CancellationReconciler)
	if !ok {
		return CancellationReconciliation{}, ErrCancellationUnavailable
	}
	return repository.ReconcileCancellation(ctx, id, force)
}

// VerifyLease checks ownership without extending the lease.
func (s *Service) VerifyLease(ctx context.Context, lease Lease) error {
	verifier, ok := s.repository.(LeaseVerifier)
	if !ok {
		return ErrLeaseVerificationUnavailable
	}
	return verifier.VerifyLease(ctx, lease)
}

// LastHeartbeat returns the last heartbeat time for a claimed job.
func (s *Service) LastHeartbeat(ctx context.Context, id string) (time.Time, error) {
	return s.repository.LastHeartbeat(ctx, id)
}

// CountQueued returns the number of queued jobs.
func (s *Service) CountQueued(ctx context.Context) (int, error) {
	return s.repository.CountQueued(ctx)
}
