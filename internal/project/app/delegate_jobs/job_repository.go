package delegate_jobs

import (
	"context"
	"errors"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"time"
)

// ErrNoQueuedJob is returned when Claim finds no claimable job.
var ErrNoQueuedJob = errors.New("no queued job available")

// ErrNotFound is returned when a job ID is not found in the store.
var ErrNotFound = errors.New("job not found")

// ErrLeaseLost is returned when a worker no longer owns the lease of a job:
// another worker claimed it, the lease expired, or the job left the running
// state. The write is rejected without mutating the row.
var ErrLeaseLost = errors.New("delegation job lease lost")

// ErrCancellationRequested is returned to the current worker after an accepted cancellation request.
var ErrCancellationRequested = errors.New("delegation job cancellation requested")

// ErrExecutionTimeout is the typed cause of a per-attempt execution deadline.
// It cancels the attempt like a cancellation does, but it is classified by the
// worker instead of being a human request.
var ErrExecutionTimeout = errors.New("delegation job execution timeout")

// Execution timeout result codes. The indeterminate code is stored when the
// provider was invoked (or that cannot be proven): the external outcome may be
// unknown, so the Job is never retried automatically.
const (
	ExecutionTimeoutResultCode              = "execution_timeout"
	ExecutionTimeoutIndeterminateResultCode = "execution_timeout_indeterminate"
)

// ErrExecutionTimeoutUnavailable is returned when a repository cannot persist
// the outcome of a fired execution deadline.
var ErrExecutionTimeoutUnavailable = errors.New("delegation job execution timeout finalization unavailable")

// ErrNotCancelable is returned when a job is not in a cancellable state.
var ErrNotCancelable = errors.New("delegation job is not cancellable")

// ErrCancellationUnavailable is returned when a repository cannot cancel jobs.
var ErrCancellationUnavailable = errors.New("delegation job cancellation unavailable")

// ErrIdempotencyConflict is returned when an idempotency key is reused with a
// different request configuration.
var ErrIdempotencyConflict = errors.New("delegation job idempotency key reused with a different request")

// ErrRetryNotAllowed is returned when a retry request is not an allowed
// pre-effect recovery transition or the durable retry budget is exhausted.
var ErrRetryNotAllowed = errors.New("delegation job retry is not allowed")

// ErrRetryUnavailable is returned when the configured repository cannot durably schedule retries.
var ErrRetryUnavailable = errors.New("delegation job retry scheduling unavailable")

// ErrCooldownUnavailable is returned when the repository cannot record a provider cooldown.
var ErrCooldownUnavailable = errors.New("delegation job provider cooldown unavailable")

// ErrCapacitySaturated is returned by a scheduled claim when claimable work
// exists but every scope it belongs to is at its shared capacity limit. It is
// backpressure, not a failure: the caller waits and retries instead of
// spinning or reporting the queue as empty.
var ErrCapacitySaturated = errors.New("delegation job capacity saturated")

// ErrChildBatchNotFound is returned when a batch ledger row is unknown.
var ErrChildBatchNotFound = errors.New("child batch not found")

// ErrChildBatchSealed is returned when a batch already holds a different seal.
var ErrChildBatchSealed = errors.New("child batch already sealed with different results")

// Lease identifies the execution that currently owns a job. Generation is the
// monotonic fencing token assigned by Claim: a worker holding a stale
// generation can no longer write to the job. It is independent of the durable
// attempt identity returned on the claimed DelegateJob.
type Lease struct {
	JobID      string
	WorkerID   string
	Generation int64
	AttemptID  string
	Provider   string
	Model      string
}

// AttemptLifecycleRepository records the start of an accepted claim without
// changing the public Job transition feed.
type AttemptLifecycleRepository interface {
	StartAttempt(ctx context.Context, lease Lease, startedAt time.Time) error
}

// AttemptQueryRepository reads the durable execution history for a Job.
type AttemptQueryRepository interface {
	ListAttempts(ctx context.Context, jobID string) ([]project.DelegateAttempt, error)
}

// StatsReader projects per-Job and per-attempt metrics from durable data. It
// is a segregated read port so the Job write interface does not grow.
type StatsReader interface {
	ReadJobStats(ctx context.Context, jobID string) (JobStats, error)
}

// RetrySchedulerRepository is an optional repository capability for durable,
// classified pre-effect retries.
type RetrySchedulerRepository interface {
	ScheduleRetry(ctx context.Context, lease Lease, decision project.DelegateRecoveryDecision, errorCode string, failedAt, nextAttemptAt time.Time) error
}

// DetailedRetrySchedulerRepository also records the sanitized decision detail.
type DetailedRetrySchedulerRepository interface {
	ScheduleRetryWithDetail(ctx context.Context, lease Lease, decision project.DelegateRecoveryDecision, errorCode string, failedAt, nextAttemptAt time.Time, detail string) error
}

// ExecutionTimeoutRepository is the optional job-store capability that closes a
// fired per-attempt deadline under the worker lease. The lease CAS is the only
// authority to write: a lost lease or a pending human cancellation wins and the
// timeout event is not written.
type ExecutionTimeoutRepository interface {
	FailExecutionTimeout(ctx context.Context, lease Lease, lineageID, stepID, output, resultCode, message, detail string, finishedAt time.Time) error
}

// ProviderCooldown is the durable shared wait of one provider scope (its name),
// so a cooldown never blocks another provider. Capped records that the
// announced wait was shortened to the shared cap.
type ProviderCooldown struct {
	Scope      string
	Until      time.Time
	ReasonCode string
	Source     string
	JobID      string
	Capped     bool
}

// ProviderCooldownRepository records a cooldown every worker of the database observes.
type ProviderCooldownRepository interface {
	SetProviderCooldown(ctx context.Context, cooldown ProviderCooldown) error
}

// ScheduledClaimRepository is an optional repository capability: a claim that
// applies the shared scheduling policy (capacity limits and anti-starvation)
// over every worker sharing the database. Repositories without it keep the
// historical claim through JobRepository.Claim.
type ScheduledClaimRepository interface {
	ClaimScheduled(ctx context.Context, claimedBy string, leaseTTL time.Duration, policy project.SchedulingPolicy) (*project.DelegateJob, error)
}

// Cancellation describes the durable state after a cancellation request.
type Cancellation struct {
	State           project.DelegateJobState
	AttemptID       string
	LeaseGeneration int64
	CancelReason    string
	Changed         bool
}

// JobRepository is the port that operates on delegation jobs.
// It is implemented by the SQLite adapter in internal/project/adapters/sqlite.
type JobRepository interface {
	// Enqueue writes a new job row before the tool responds, so a work enqueued
	// survives the death of the client.
	Enqueue(ctx context.Context, job *project.DelegateJob) error

	// Claim atomically claims a queued job whose lease is empty or expired,
	// or a running job whose lease has expired (worker died), marks it
	// running with claimedBy and leaseExpiresAt=now+leaseTTL, and returns it.
	// Each successful claim creates a new durable attempt; a claim that loses
	// the compare-and-set creates none. LeaseGeneration remains the fencing token.
	Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*project.DelegateJob, error)

	// Complete marks a job as done and records its lineage_id, step_id, output
	// and finished_at. It only succeeds while lease still owns the job.
	Complete(ctx context.Context, lease Lease, lineageID string, stepID string, output string, finishedAt time.Time) error

	// PauseNeedsInput pauses a running job with a pending question, clears the lease and records question.
	PauseNeedsInput(ctx context.Context, lease Lease, question string, lineageID string, stepID string) error

	// PauseAwaitingReview pauses a job awaiting review approval, clears the lease, and records output and lineage.
	PauseAwaitingReview(ctx context.Context, lease Lease, lineageID string, stepID string, output string) error

	// ResumeWithAnswer transitions a job paused in needs_input to queued, attaching the user answer.
	ResumeWithAnswer(ctx context.Context, id string, answer string) error

	// ResolveSuspendedJob applies the outcome of a resumed review to a job
	// suspended in awaiting_review_approval or needs_input without a live lease.
	ResolveSuspendedJob(ctx context.Context, id, lineageID, stepID, output string, awaitingReview bool) error

	// FindByIdempotencyKey searches for an existing job with the matching idempotency key.
	FindByIdempotencyKey(ctx context.Context, key string) (*project.DelegateJob, error)

	// Fail marks a job as failed and records the error and finished_at.
	Fail(ctx context.Context, lease Lease, errorMessage string, finishedAt time.Time) error

	// FailProvider stores the classified failure and its lineage atomically.
	FailProvider(ctx context.Context, lease Lease, lineageID, code, message string, finishedAt time.Time) error

	// Expire marks a stale queued job as expired and records the reason and finished_at.
	Expire(ctx context.Context, id string, reason string, finishedAt time.Time) error

	// ExpireClaimed expires a stale queued job only while its claimant owns it.
	ExpireClaimed(ctx context.Context, lease Lease, reason string, finishedAt time.Time) error

	// Skip marks a job as skipped and records the reason and finished_at.
	Skip(ctx context.Context, lease Lease, reason string, finishedAt time.Time) error

	// Get returns the job with the given ID, or ErrNotFound.
	Get(ctx context.Context, id string) (*project.DelegateJob, error)

	// List returns all jobs matching an optional state filter, ordered by seq.
	// If kind is empty, all jobs are returned.
	List(ctx context.Context, kind ...string) ([]project.DelegateJob, error)

	// Heartbeat renews the lease on a running job.
	Heartbeat(ctx context.Context, lease Lease, leaseExpiresAt time.Time) error

	// LastHeartbeat returns the lease expiry for a job (proxy for last heartbeat).
	// Zero time means no lease.
	LastHeartbeat(ctx context.Context, id string) (time.Time, error)

	// MaxSeq returns the maximum sequence number used.
	MaxSeq(ctx context.Context) (int, error)

	// CountQueued returns the number of jobs in queued state.
	CountQueued(ctx context.Context) (int, error)
}

// CancellationRepository is an optional job-store capability implemented by the SQLite adapter.
type CancellationRepository interface {
	// RequestCancellation records the motive with the cancellation. The reason
	// must already be sanitized; a repeated request keeps the first motive.
	RequestCancellation(ctx context.Context, id, reason string) (Cancellation, error)
	ConfirmCancellation(ctx context.Context, lease Lease, lineageID, stepID, output string, finishedAt time.Time) error
}

// GroupCancellationMemberOutcome classifies what a group cancellation did to
// one member. Terminal members are reported, never overwritten.
type GroupCancellationMemberOutcome string

const (
	GroupMemberCancelled         GroupCancellationMemberOutcome = "cancelled"
	GroupMemberAlreadyCancelled  GroupCancellationMemberOutcome = "already_cancelled"
	GroupMemberCancelling        GroupCancellationMemberOutcome = "cancelling"
	GroupMemberAlreadyCancelling GroupCancellationMemberOutcome = "already_cancelling"
	GroupMemberSkippedTerminal   GroupCancellationMemberOutcome = "skipped_terminal"
	// GroupMemberNotCancelable marks a member the individual CAS refuses,
	// such as a running Job without a live lease and matching Attempt.
	GroupMemberNotCancelable GroupCancellationMemberOutcome = "not_cancelable"
)

// GroupCancellationMember is the durable outcome for one member of a group.
type GroupCancellationMember struct {
	JobID           string
	State           project.DelegateJobState
	Outcome         GroupCancellationMemberOutcome
	CancelReason    string
	AttemptID       string
	LeaseGeneration int64
	Changed         bool
}

// GroupCancellation is the aggregate outcome of one group cancellation call.
// Repeating the call is idempotent: members already handled report their
// unchanged outcome and no new event is written.
type GroupCancellation struct {
	GroupID string
	Members []GroupCancellationMember
	Changed int
}

// GroupCancellationRepository is an optional job-store capability that
// cancels every cancelable member of a group with a per-member result.
type GroupCancellationRepository interface {
	// RequestGroupCancellation applies the individual cancellation CAS to each
	// member in one transaction. The reason must already be sanitized; the
	// first stored motive per member is kept.
	RequestGroupCancellation(ctx context.Context, groupID, reason string) (GroupCancellation, error)
}

// CascadeCancellationMember is the durable outcome for one Job visited by a
// cascade. Depth is 0 for the target and grows with the distance in the
// reconstructed parent-to-child tree. The per-Job outcome is shared with group
// cancellation because both apply the same CAS.
type CascadeCancellationMember struct {
	GroupCancellationMember
	Depth int
}

// CascadeBatchSeal is the ledger state of one approved batch owned by a
// cascade member once the cascade reached its fixed point. Sealed is false
// when an external batch still has non-terminal children: Pending names them
// so repeating the cascade can finish the seal. Native batches seal host_owned
// because Pandorx cannot stop or confirm an agent the host owns.
type CascadeBatchSeal struct {
	BatchID string
	Mode    project.ChildBatchMode
	Outcome project.ChildBatchOutcome
	Sealed  bool
	Units   int
	Pending []string
}

// CascadeCancellation is the aggregate outcome of one cascade cancellation.
// Members are ordered target-first and then by depth. Batches reports the
// open child batches sealed after the fixed point (or left open with their
// pending children). Repeating the call is idempotent and recovers any member
// or batch left pending by a partial run.
type CascadeCancellation struct {
	RootID  string
	Members []CascadeCancellationMember
	Batches []CascadeBatchSeal
	Changed int
}

// CascadeCancellationRepository is an optional job-store capability that
// cancels a Job and every dispatched descendant, target first.
type CascadeCancellationRepository interface {
	// RequestCascadeCancellation cancels the target first, then every
	// non-terminal descendant, re-enumerating until a fixed point so a
	// concurrent child dispatch is covered. After the fixed point it seals
	// every open approved batch of the cancelled members: external batches as
	// cancelled from their terminal Job states, native ones as host_owned.
	// The reason must already be sanitized; the first stored motive per Job is
	// kept.
	RequestCascadeCancellation(ctx context.Context, rootID, reason string) (CascadeCancellation, error)
}

// CancellationReconciliation is the durable outcome of reconciling one job in
// the cancelling state.
type CancellationReconciliation struct {
	JobID        string
	State        project.DelegateJobState
	AttemptState project.DelegateAttemptState
	ResultCode   string
	CancelReason string
	Changed      bool
	Forced       bool
	Message      string
}

// CancellationReconciler resolves a Job stuck in cancelling without re-running it.
type CancellationReconciler interface {
	// ReconcileCancellation finalizes a cancelling Job from evidence; with
	// force it closes an unconfirmed stop as failed/cancellation_indeterminate.
	ReconcileCancellation(ctx context.Context, id string, force bool) (CancellationReconciliation, error)
}

// ChildBatchRepository is the durable ledger of child batches: decision,
// typed mode and sealed results, external or native.
type ChildBatchRepository interface {
	// DecideChildBatch records approve/reject and the proposal's typed mode.
	DecideChildBatch(ctx context.Context, parent *project.DelegateJob, batch, decision string) error
	// SealChildBatch stores a batch seal without overwriting a different one
	// and returns the canonical sealed payload.
	SealChildBatch(ctx context.Context, batch string, results project.ChildBatchResults) (string, error)
	// GetChildBatch reads the ledger row of a batch.
	GetChildBatch(ctx context.Context, batch string) (project.ChildBatch, error)
}
