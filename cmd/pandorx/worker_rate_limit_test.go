package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// rateLimitProvider returns the typed signal an adapter builds, with no
// string matching in the worker.
type rateLimitProvider struct {
	run_flow.Provider
	limit *run_flow.ProviderRateLimit
}

func (p *rateLimitProvider) Complete(context.Context, run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	return run_flow.ProviderResponse{}, p.limit
}

// TestExecuteJobNeverRetriesPostEffectRateLimitButCoolsProvider is D6: an
// ambiguous (post-start) rate limit never re-runs the Job even when the
// provider announces Retry-After; it only leaves a shared cooldown that holds
// its provider and not the others.
func TestExecuteJobNeverRetriesPostEffectRateLimitButCoolsProvider(t *testing.T) {
	ctx := context.Background()
	provider := &rateLimitProvider{Provider: mock.New(), limit: &run_flow.ProviderRateLimit{
		Provider: "mock", Model: "a-model", RetryAfter: time.Hour, RetryAfterKnown: true,
		BeforeEffect: false, Err: errors.New("429 after start"),
	}}
	cfg, cmd, jobSvc, _, _ := newWorkerLeaseFixture(t, provider)
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{
		ID: "job-rate", Role: "implementer", Provider: "mock", Model: "a-model",
		Task: "rate limited", MaxAttempts: 4, RequireReviewApproval: new(bool),
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	job, err := jobSvc.Claim(ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := executeJobWithRetryJitter(ctx, cmd, cfg, jobSvc, job, time.Minute, func(time.Duration) time.Duration { return 0 }); err == nil {
		t.Fatal("post-effect rate limit was reported as a successful retry")
	}
	stored, err := jobSvc.Get(ctx, job.ID)
	if err != nil || stored.State != string(project.DelegateJobFailed) || stored.RetryCount != 0 || stored.ResultCode != run_flow.ProviderRateLimited {
		t.Fatalf("failed job = %+v, %v; want no retry and the sanitized code", stored, err)
	}
}
