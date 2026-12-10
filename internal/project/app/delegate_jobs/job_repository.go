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

// ErrIdempotencyConflict indicates reuse of a key for a different request.
var ErrIdempotencyConflict = errors.New("delegation job idempotency key reused with a different request")

// JobRepository is the port that operates on delegation jobs.
// It is implemented by the SQLite adapter in internal/project/adapters/sqlite.
type JobRepository interface {
	// Enqueue writes a new job row before the tool responds, so a work enqueued
	// survives the death of the client.
	Enqueue(ctx context.Context, job *project.DelegateJob) error

	// Claim atomically claims a queued job whose lease is empty or expired,
	// or a running job whose lease has expired (worker died), marks it
	// running with claimedBy and leaseExpiresAt=now+leaseTTL, and returns it.
	// It must be atomic: two workers must not claim the same job.
	Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*project.DelegateJob, error)

	// Complete marks a job as done and records its lineage_id, step_id, output
	// and finished_at.
	Complete(ctx context.Context, id string, lineageID string, stepID string, output string, finishedAt time.Time) error

	// PauseNeedsInput pauses a running job with a pending question, clears the lease and records question.
	PauseNeedsInput(ctx context.Context, id string, question string, lineageID string, stepID string) error

	// PauseAwaitingReview pauses a job awaiting review approval, clears the lease, and records output and lineage.
	PauseAwaitingReview(ctx context.Context, id string, lineageID string, stepID string, output string) error

	// ResumeWithAnswer transitions a job paused in needs_input to queued, attaching the user answer.
	ResumeWithAnswer(ctx context.Context, id string, answer string) error

	// FindByIdempotencyKey searches for an existing job with the matching idempotency key.
	FindByIdempotencyKey(ctx context.Context, key string) (*project.DelegateJob, error)

	// Fail marks a job as failed and records the error and finished_at.
	Fail(ctx context.Context, id string, errorMessage string, finishedAt time.Time) error

	// FailProvider stores the classified failure and its lineage atomically.
	FailProvider(ctx context.Context, id, lineageID, code, message string, finishedAt time.Time) error

	// Expire marks a stale queued job as expired and records the reason and finished_at.
	Expire(ctx context.Context, id string, reason string, finishedAt time.Time) error

	// Skip marks a job as skipped and records the reason and finished_at.
	Skip(ctx context.Context, id string, reason string, finishedAt time.Time) error

	// Get returns the job with the given ID, or ErrNotFound.
	Get(ctx context.Context, id string) (*project.DelegateJob, error)

	// List returns all jobs matching an optional state filter, ordered by seq.
	// If kind is empty, all jobs are returned.
	List(ctx context.Context, kind ...string) ([]project.DelegateJob, error)

	// Heartbeat renews the lease on a running job.
	Heartbeat(ctx context.Context, id string, leaseExpiresAt time.Time) error

	// LastHeartbeat returns the lease expiry for a job (proxy for last heartbeat).
	// Zero time means no lease.
	LastHeartbeat(ctx context.Context, id string) (time.Time, error)

	// MaxSeq returns the maximum sequence number used.
	MaxSeq(ctx context.Context) (int, error)

	// CountQueued returns the number of jobs in queued state.
	CountQueued(ctx context.Context) (int, error)
}
