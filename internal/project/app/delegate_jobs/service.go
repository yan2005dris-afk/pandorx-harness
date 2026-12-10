package delegate_jobs

import (
	"context"
	"errors"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// DefaultQueuedTTL is the default maximum age for an unhandled job in queued state.
const DefaultQueuedTTL = 30 * time.Minute

// Service orchestrates delegation job operations: enqueue, claim, complete, fail,
// heartbeat, and list. It validates the input and assigns the seq for enqueued
// jobs.
type Service struct {
	repository JobRepository
	queueTTL   time.Duration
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

// Enqueue writes a new job row before the tool responds, so a work enqueued
// survives the death of the client. It assigns the next sequence number.
func (s *Service) Enqueue(ctx context.Context, job *project.DelegateJob) error {
	if job == nil {
		return errors.New("delegate_jobs: job is nil")
	}
	now := time.Now().UTC()
	if job.CreatedAt.IsZero() {
		job.CreatedAt = now
	}
	if job.State == "" {
		job.State = string(project.DelegateJobQueued)
	}
	return s.repository.Enqueue(ctx, job)
}

// Claim atomically claims a queued job whose lease is empty or expired, marks it
// running with claimed_by and lease_expires_at, and returns it.
// If a claimed job is older than queueTTL, it is marked expired and the next
// claimable job is claimed without invoking any LLM provider.
func (s *Service) Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*project.DelegateJob, error) {
	for {
		job, err := s.repository.Claim(ctx, claimedBy, leaseTTL)
		if err != nil {
			return nil, err
		}
		if job == nil {
			return nil, nil
		}
		now := time.Now().UTC()
		if s.queueTTL > 0 && !job.CreatedAt.IsZero() && now.Sub(job.CreatedAt) > s.queueTTL {
			if err := s.repository.Expire(ctx, job.ID, "job expired in queue", now); err != nil {
				return nil, err
			}
			continue
		}
		return job, nil
	}
}

// Complete marks a job as done and records its lineage_id, step_id, output and
// finished_at.
func (s *Service) Complete(ctx context.Context, id string, lineageID string, stepID string, output string, finishedAt time.Time) error {
	return s.repository.Complete(ctx, id, lineageID, stepID, output, finishedAt)
}

// PauseNeedsInput pauses a running job with a pending question, clears the lease and records question.
func (s *Service) PauseNeedsInput(ctx context.Context, id string, question string, lineageID string, stepID string) error {
	return s.repository.PauseNeedsInput(ctx, id, question, lineageID, stepID)
}

// PauseAwaitingReview pauses a job awaiting review approval, clears the lease, and records output and lineage.
func (s *Service) PauseAwaitingReview(ctx context.Context, id string, lineageID string, stepID string, output string) error {
	return s.repository.PauseAwaitingReview(ctx, id, lineageID, stepID, output)
}

// ResumeWithAnswer transitions a job paused in needs_input to queued, attaching the user answer.
func (s *Service) ResumeWithAnswer(ctx context.Context, id string, answer string) error {
	return s.repository.ResumeWithAnswer(ctx, id, answer)
}

// FindByIdempotencyKey looks up a job by its client-supplied idempotency key.
func (s *Service) FindByIdempotencyKey(ctx context.Context, key string) (*project.DelegateJob, error) {
	return s.repository.FindByIdempotencyKey(ctx, key)
}

// Fail marks a job as failed and records the error and finished_at.
func (s *Service) Fail(ctx context.Context, id string, errorMessage string, finishedAt time.Time) error {
	return s.repository.Fail(ctx, id, errorMessage, finishedAt)
}

// FailProvider stores the provider failure before it is reported to watchers.
func (s *Service) FailProvider(ctx context.Context, id, lineageID, code, message string, finishedAt time.Time) error {
	return s.repository.FailProvider(ctx, id, lineageID, code, message, finishedAt)
}

// Expire marks a stale queued job as expired and records the reason and finished_at.
func (s *Service) Expire(ctx context.Context, id string, reason string, finishedAt time.Time) error {
	return s.repository.Expire(ctx, id, reason, finishedAt)
}

// Skip marks a job as skipped and records the reason and finished_at.
func (s *Service) Skip(ctx context.Context, id string, reason string, finishedAt time.Time) error {
	return s.repository.Skip(ctx, id, reason, finishedAt)
}

// Get returns the job with the given ID, or not found.
func (s *Service) Get(ctx context.Context, id string) (*project.DelegateJob, error) {
	return s.repository.Get(ctx, id)
}

// List returns all jobs matching a filter, ordered by seq.
func (s *Service) List(ctx context.Context, kind ...string) ([]project.DelegateJob, error) {
	return s.repository.List(ctx, kind...)
}

// Heartbeat updates the lease on a claimed job.
func (s *Service) Heartbeat(ctx context.Context, id string, leaseExpiresAt time.Time) error {
	return s.repository.Heartbeat(ctx, id, leaseExpiresAt)
}

// LastHeartbeat returns the last heartbeat time for a claimed job.
func (s *Service) LastHeartbeat(ctx context.Context, id string) (time.Time, error) {
	return s.repository.LastHeartbeat(ctx, id)
}

// CountQueued returns the number of queued jobs.
func (s *Service) CountQueued(ctx context.Context) (int, error) {
	return s.repository.CountQueued(ctx)
}
