package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func zeroJitter(time.Duration) time.Duration { return 0 }

// TestWorkerRetryDecisionUsesTimeoutCauseOnlyBeforeEffect is S5/S6: the
// timeout-before-effect cause is retryable, and an indeterminate timeout is
// never retried.
func TestWorkerRetryDecisionUsesTimeoutCauseOnlyBeforeEffect(t *testing.T) {
	job := &project.DelegateJob{MaxAttempts: 4}
	before := workerRetryDecision(job, project.DelegateRecoveryCauseTimeoutBeforeEffect, zeroJitter)
	if !before.Retry || before.Class != project.DelegateRecoveryClassRetryableBeforeEffect {
		t.Fatalf("timeout-before-effect decision = %+v, want a retryable-before-effect retry", before)
	}
	after := workerRetryDecision(job, project.DelegateRecoveryCauseTimeoutIndeterminate, zeroJitter)
	if after.Retry || after.Class != project.DelegateRecoveryClassIndeterminate {
		t.Fatalf("indeterminate timeout decision = %+v, want no retry", after)
	}
}

// TestExecutionTimeoutDetailReportsOnlyMeasuredUsage is S7: the bounded detail
// says "unknown" instead of inventing zero consumption, and reports real
// counters as valid JSON when a late provider result measured them.
func TestExecutionTimeoutDetailReportsOnlyMeasuredUsage(t *testing.T) {
	job := &project.DelegateJob{Provider: "mock", Model: "m", LeaseGeneration: 2}
	unknown := executionTimeoutDetail(job, time.Minute, 90*time.Second, executionUsage{})
	for _, want := range []string{`"timeout_ms":60000`, `"elapsed_ms":90000`, `"attempt":2`, `"usage":"unknown"`} {
		if !strings.Contains(unknown, want) {
			t.Fatalf("unknown-usage detail = %s, want %s", unknown, want)
		}
	}
	measured := executionTimeoutDetail(job, time.Minute, 90*time.Second, executionUsage{TokensIn: 10, TokensOut: 5, CostUSD: 0.25})
	var decoded struct {
		Usage struct {
			TokensIn  int     `json:"tokens_in"`
			TokensOut int     `json:"tokens_out"`
			CostUSD   float64 `json:"cost_usd"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(measured), &decoded); err != nil {
		t.Fatalf("detail is not valid JSON: %v (%s)", err, measured)
	}
	if decoded.Usage.TokensIn != 10 || decoded.Usage.TokensOut != 5 || decoded.Usage.CostUSD != 0.25 {
		t.Fatalf("measured usage = %+v, want 10/5/0.25", decoded.Usage)
	}
}

// enqueueAndClaimTimeoutJob creates a Job with an execution budget and claims
// it, so started_at (the claim) is the start of the per-attempt budget.
func enqueueAndClaimTimeoutJob(t *testing.T, ctx context.Context, service *delegate_jobs.Service, id, owner string, leaseTTL, timeout time.Duration) *project.DelegateJob {
	t.Helper()
	if err := service.Enqueue(ctx, &project.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "a-model", Task: "exercise the execution deadline",
		MaxAttempts: 4, RequireReviewApproval: new(bool), ExecutionTimeoutMS: timeout.Milliseconds(),
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	job, err := service.Claim(ctx, owner, leaseTTL)
	if err != nil {
		t.Fatalf("claim as %s: %v", owner, err)
	}
	return job
}

// TestExecutionDeadline is S3: the deadline is the claim plus the budget, and
// a zero (or invalid) timeout disables it instead of falling back to a default.
func TestExecutionDeadline(t *testing.T) {
	started := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	now := started.Add(time.Hour)
	for _, test := range []struct {
		name      string
		timeoutMS int64
		started   time.Time
		bounded   bool
		want      time.Time
	}{
		{name: "zero disables", timeoutMS: 0, started: started},
		{name: "negative disables", timeoutMS: -1, started: started},
		{name: "positive starts at the claim", timeoutMS: 90_000, started: started, bounded: true, want: started.Add(90 * time.Second)},
		{name: "missing claim falls back to now", timeoutMS: 90_000, bounded: true, want: now.Add(90 * time.Second)},
	} {
		t.Run(test.name, func(t *testing.T) {
			job := &project.DelegateJob{StartedAt: test.started, ExecutionTimeoutMS: test.timeoutMS}
			got, bounded := executionDeadline(job, now)
			if bounded != test.bounded || (bounded && !got.Equal(test.want)) {
				t.Fatalf("executionDeadline = %v, %t; want %v, %t", got, bounded, test.want, test.bounded)
			}
		})
	}
}

// TestExecuteJobExecutionTimeoutAfterInvocationIsIndeterminate is S5: a
// deadline that fires after the provider was invoked is terminal and
// indeterminate. It is never retried, never paused and never done, and a live
// heartbeat (the lease is shorter than the budget) does not extend it.
func TestExecuteJobExecutionTimeoutAfterInvocationIsIndeterminate(t *testing.T) {
	ctx := context.Background()
	provider := newLeaseCancellationProvider()
	cfg, cmd, jobSvc, repo, events := newWorkerLeaseFixture(t, provider)
	t.Cleanup(provider.finish)
	job := enqueueAndClaimTimeoutJob(t, ctx, jobSvc, "job-timeout-invoked", "worker-a", 300*time.Millisecond, 600*time.Millisecond)

	finished := make(chan error, 1)
	go func() { finished <- executeJob(ctx, cmd, cfg, jobSvc, job, 300*time.Millisecond) }()
	waitWorkerLeaseSignal(t, provider.started, "provider start")
	if cause := waitWorkerLeaseCause(t, provider.canceled); !errors.Is(cause, delegate_jobs.ErrExecutionTimeout) {
		t.Fatalf("provider cancellation cause = %v, want ErrExecutionTimeout", cause)
	}
	provider.finish()
	if err := waitWorkerLeaseResult(t, finished); !errors.Is(err, delegate_jobs.ErrExecutionTimeout) {
		t.Fatalf("executeJob error = %v, want the typed timeout cause", err)
	}

	stored, err := jobSvc.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get timed out job: %v", err)
	}
	if stored.State != string(project.DelegateJobFailed) || stored.ResultCode != delegate_jobs.ExecutionTimeoutIndeterminateResultCode || stored.RetryCount != 0 {
		t.Fatalf("timed out job = %+v, want a terminal indeterminate failure without retry", stored)
	}
	if stored.ClaimedBy != "" || !stored.LeaseExpiresAt.IsZero() {
		t.Fatalf("timed out job kept its lease: claimed_by=%q lease_expires_at=%v", stored.ClaimedBy, stored.LeaseExpiresAt)
	}
	attempts, err := repo.ListAttempts(ctx, job.ID)
	if err != nil {
		t.Fatalf("list attempts: %v", err)
	}
	if len(attempts) != 1 || attempts[0].State != project.DelegateAttemptFailed || attempts[0].ResultCode != delegate_jobs.ExecutionTimeoutIndeterminateResultCode {
		t.Fatalf("attempt history = %+v, want one failed indeterminate attempt", attempts)
	}
	jobEvents, err := repo.ListJobEvents(ctx, job.ID, 0, 100)
	if err != nil {
		t.Fatalf("list job events: %v", err)
	}
	last := jobEvents[len(jobEvents)-1]
	if last.CauseCode != project.JobEventCauseExecutionTimeout || last.State != string(project.DelegateJobFailed) {
		t.Fatalf("last durable event = %+v, want execution_timeout -> failed", last)
	}
	for _, event := range jobEvents {
		if event.CauseCode == project.JobEventCauseCompleted {
			t.Fatalf("a timed out job published a completion event: %+v", event)
		}
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.State != string(project.DelegateJobFailed) {
		t.Fatalf("completion event = %+v, want failed", event)
	}
}

// TestExecuteJobExecutionTimeoutBeforeInvocationSchedulesRetry is S5: when the
// deadline fires before the first provider call is made, no external effect is
// possible, so the existing retry policy requeues the Job with the typed code.
func TestExecuteJobExecutionTimeoutBeforeInvocationSchedulesRetry(t *testing.T) {
	ctx := context.Background()
	provider := &workerRetryStartFailureProvider{Provider: mock.New()}
	cfg, cmd, jobSvc, repo, events := newWorkerLeaseFixture(t, provider)
	cfg.Authorization = blockingAuth{}
	job := enqueueAndClaimTimeoutJob(t, ctx, jobSvc, "job-timeout-before", "worker-a", time.Minute, 150*time.Millisecond)

	if err := executeJobWithRetryJitter(ctx, cmd, cfg, jobSvc, job, time.Minute, zeroJitter); err != nil {
		t.Fatalf("executeJobWithRetryJitter after a pre-effect timeout = %v, want a scheduled retry", err)
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls = %d, want none before the invocation marker", provider.calls)
	}
	stored, err := jobSvc.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get requeued job: %v", err)
	}
	if stored.State != string(project.DelegateJobQueued) || stored.RetryCount != 1 || stored.LastErrorCode != delegate_jobs.ExecutionTimeoutResultCode {
		t.Fatalf("requeued job = %+v, want queued with one execution_timeout retry", stored)
	}
	if stored.NextAttemptAt.IsZero() || stored.ClaimedBy != "" {
		t.Fatalf("requeued job kept its owner or lost its next attempt: %+v", stored)
	}
	attempts, err := repo.ListAttempts(ctx, job.ID)
	if err != nil {
		t.Fatalf("list attempts: %v", err)
	}
	if len(attempts) != 1 || attempts[0].State != project.DelegateAttemptFailed || attempts[0].ResultCode != delegate_jobs.ExecutionTimeoutResultCode {
		t.Fatalf("attempt history = %+v, want one failed execution_timeout attempt", attempts)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.State != string(project.DelegateJobQueued) || event.ResultCode != delegate_jobs.ExecutionTimeoutResultCode {
		t.Fatalf("retry event = %+v, want queued/execution_timeout", event)
	}
}

// blockingAuth keeps the worker before the first provider call until the
// attempt deadline fires, which is the only way to prove a pre-effect timeout.
type blockingAuth struct{}

func (blockingAuth) DelegationAllowed(ctx context.Context) (bool, error) {
	<-ctx.Done()
	return false, ctx.Err()
}

// lateProvider ignores the deadline for its first call: it waits for the
// attempt context to be done and only then returns a result, so the worker sees
// a result that arrived too late. Later calls reuse the deterministic mock.
type lateProvider struct {
	run_flow.Provider
	started       chan struct{}
	deadlineFired chan struct{}
	release       chan struct{}
	once          sync.Once
	first         run_flow.ProviderResponse
}

func newLateProvider(first run_flow.ProviderResponse) *lateProvider {
	return &lateProvider{
		Provider: mock.New(), started: make(chan struct{}),
		deadlineFired: make(chan struct{}), release: make(chan struct{}), first: first,
	}
}

func (p *lateProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	late := false
	p.once.Do(func() { late = true; close(p.started) })
	if !late {
		return p.Provider.Complete(context.WithoutCancel(ctx), req)
	}
	// Ignore the deadline on purpose: only the test releases this call.
	<-ctx.Done()
	close(p.deadlineFired)
	<-p.release
	return p.first, nil
}

// detachedSink keeps lineage persistence working after the deadline fired, so
// the test reaches the worker gates instead of failing in the flow's own save.
type detachedSink struct{ run_flow.LineageSink }

func (s detachedSink) Save(ctx context.Context, lineage *orchestration.Lineage) error {
	return s.LineageSink.Save(context.WithoutCancel(ctx), lineage)
}

func (s detachedSink) Load(ctx context.Context, lineageID string) (*orchestration.Lineage, error) {
	return s.LineageSink.Load(context.WithoutCancel(ctx), lineageID)
}

// waitLateProviderStart waits for the first provider call, reporting an early
// worker return instead of hiding it behind a five-second timeout.
func waitLateProviderStart(t *testing.T, provider *lateProvider, finished <-chan error, stderr fmt.Stringer, jobSvc *delegate_jobs.Service, jobID string) {
	t.Helper()
	select {
	case <-provider.started:
	case err := <-finished:
		stored, _ := jobSvc.Get(context.Background(), jobID)
		t.Fatalf("executeJob returned before the provider was called: %v state=%+v\nworker output:\n%s", err, stored, stderr)
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for provider start\nworker output:\n%s", stderr)
	}
}

// TestExecuteJobExecutionTimeoutGatesCompletion is S4: a provider that ignored
// the deadline and returned success must not complete the Job.
func TestExecuteJobExecutionTimeoutGatesCompletion(t *testing.T) {
	ctx := context.Background()
	provider := newLateProvider(run_flow.ProviderResponse{Output: "late work"})
	cfg, cmd, jobSvc, _, events := newWorkerLeaseFixture(t, provider)
	cfg.Sink = detachedSink{LineageSink: cfg.Sink}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	job := enqueueAndClaimTimeoutJob(t, ctx, jobSvc, "job-timeout-late-success", "worker-a", time.Minute, 2*time.Second)

	finished := make(chan error, 1)
	go func() { finished <- executeJob(ctx, cmd, cfg, jobSvc, job, time.Minute) }()
	waitLateProviderStart(t, provider, finished, &stderr, jobSvc, job.ID)
	waitWorkerLeaseSignal(t, provider.deadlineFired, "attempt deadline")
	close(provider.release)
	_ = waitWorkerLeaseResult(t, finished)

	stored, err := jobSvc.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if stored.State == string(project.DelegateJobDone) {
		t.Fatalf("a job completed after its deadline: %+v", stored)
	}
	if stored.State != string(project.DelegateJobFailed) || stored.ResultCode != delegate_jobs.ExecutionTimeoutIndeterminateResultCode {
		t.Fatalf("late success = %+v, want failed/execution_timeout_indeterminate", stored)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.State == string(project.DelegateJobDone) {
		t.Fatalf("completion event = %+v, want a non-done outcome", event)
	}
}

// TestExecuteJobExecutionTimeoutGatesPause is S4: a late needs_input result
// must not pause the Job past its deadline.
func TestExecuteJobExecutionTimeoutGatesPause(t *testing.T) {
	ctx := context.Background()
	provider := newLateProvider(run_flow.ProviderResponse{Output: `PANDORX_NEEDS_INPUT {"question":"late?"}`})
	cfg, cmd, jobSvc, _, events := newWorkerLeaseFixture(t, provider)
	cfg.Sink = detachedSink{LineageSink: cfg.Sink}
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	job := enqueueAndClaimTimeoutJob(t, ctx, jobSvc, "job-timeout-late-pause", "worker-a", time.Minute, 2*time.Second)

	finished := make(chan error, 1)
	go func() { finished <- executeJob(ctx, cmd, cfg, jobSvc, job, time.Minute) }()
	waitLateProviderStart(t, provider, finished, &stderr, jobSvc, job.ID)
	waitWorkerLeaseSignal(t, provider.deadlineFired, "attempt deadline")
	close(provider.release)
	_ = waitWorkerLeaseResult(t, finished)

	stored, err := jobSvc.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if stored.State == string(project.DelegateJobNeedsInput) {
		t.Fatalf("a job paused after its deadline: %+v", stored)
	}
	if stored.State != string(project.DelegateJobFailed) {
		t.Fatalf("late pause = %+v, want a terminal failure", stored)
	}
	for _, event := range events.snapshot() {
		if event.JobID == job.ID && event.State == string(project.DelegateJobNeedsInput) {
			t.Fatalf("a timed out job emitted a needs_input event: %+v", event)
		}
	}
}
