package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/cliexec"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/workerpool"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestExecuteJobLeaseExpiryCancelsProviderAndFailsIndeterminate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := newLeaseCancellationProvider()
	cfg, cmd, jobSvcA, repoB, events := newWorkerLeaseFixture(t, provider)
	t.Cleanup(provider.finish)
	jobA := enqueueAndClaimWorkerLeaseJob(t, ctx, jobSvcA, "job-lease-loss", "worker-a", 150*time.Millisecond)

	finished := make(chan error, 1)
	go func() {
		finished <- executeJob(ctx, cmd, cfg, jobSvcA, jobA, 150*time.Millisecond)
	}()
	waitWorkerLeaseSignal(t, provider.started, "provider start")

	// Expire A's fenced lease, then let an independent SQLite connection
	// terminalize it before A's provider is allowed to return.
	if err := repoB.Heartbeat(ctx, leaseOf(jobA), time.Now().UTC().Add(-time.Hour)); err != nil && !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("expire A lease: %v", err)
	}
	jobSvcB := delegate_jobs.NewService(repoB)
	if _, err := jobSvcB.Claim(ctx, "worker-b", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("worker B claim after expired lease = %v, want ErrNoQueuedJob", err)
	}

	cause := waitWorkerLeaseCause(t, provider.canceled)
	if !errors.Is(cause, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("provider cancellation cause = %v, want ErrLeaseLost", cause)
	}
	provider.finish()
	if err := waitWorkerLeaseResult(t, finished); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("executeJob error = %v, want ErrLeaseLost", err)
	}

	got, err := jobSvcB.Get(ctx, jobA.ID)
	if err != nil {
		t.Fatalf("get expired job: %v", err)
	}
	if got.State != string(project.DelegateJobFailed) || got.ResultCode != "lease_expired_indeterminate" || got.LeaseGeneration != jobA.LeaseGeneration {
		t.Fatalf("expired job = %+v, want terminal indeterminate failure without another generation", got)
	}
	if event := workerLeaseCompletion(events.snapshot(), jobA.ID); event != nil {
		t.Fatalf("A published a terminal job event: %+v", *event)
	}
}

func TestExecuteJobSchedulesPreEffectRetryWithInjectedJitter(t *testing.T) {
	ctx := context.Background()
	provider := &workerRetryStartFailureProvider{Provider: mock.New()}
	cfg, cmd, jobSvc, repo, _ := newWorkerLeaseFixture(t, provider)
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{
		ID: "job-retry-jitter", Role: "implementer", Provider: "mock", Model: "a-model",
		Task: "retry before provider effect", MaxAttempts: 4, RequireReviewApproval: new(bool),
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	job, err := jobSvc.Claim(ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	var jitterMax time.Duration
	var jitterCalledAt time.Time
	before := time.Now()
	err = executeJobWithRetryJitter(ctx, cmd, cfg, jobSvc, job, time.Minute, func(max time.Duration) time.Duration {
		jitterMax = max
		jitterCalledAt = time.Now()
		return max / 2
	})
	if err != nil {
		t.Fatalf("executeJobWithRetryJitter: %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want one pre-effect failure", provider.calls)
	}
	if jitterMax != time.Second {
		t.Fatalf("jitter input = %s, want 1s initial backoff", jitterMax)
	}

	got, err := jobSvc.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get scheduled retry: %v", err)
	}
	if got.State != string(project.DelegateJobQueued) || got.RetryCount != 1 || got.MaxAttempts != 4 || got.LastErrorCode != "provider_start_transient" {
		t.Fatalf("scheduled retry = %+v", got)
	}
	remaining := got.NextAttemptAt.Sub(jitterCalledAt)
	if remaining < 400*time.Millisecond || remaining > 500*time.Millisecond || !got.NextAttemptAt.After(before) {
		t.Fatalf("next_attempt_at remaining delay = %s, want the injected 500ms jitter", remaining)
	}
	attempts, err := repo.ListAttempts(ctx, job.ID)
	if err != nil {
		t.Fatalf("list attempts: %v", err)
	}
	if len(attempts) != 1 || attempts[0].Number != 1 || attempts[0].State != project.DelegateAttemptFailed || attempts[0].ResultCode != "provider_start_transient" {
		t.Fatalf("pre-effect attempt history = %+v, want one failed attempt", attempts)
	}
}

type workerRetryStartFailureProvider struct {
	run_flow.Provider
	calls int
}

func (p *workerRetryStartFailureProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.calls++
	return run_flow.ProviderResponse{}, &cliexec.RunError{
		Kind: cliexec.KindFailed, Err: errors.New("temporary process start failure"), RetryableBeforeEffect: true,
	}
}

func TestExecuteJobHeartbeatFailureCancelsProvider(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := newLeaseCancellationProvider()
	cfg, cmd, _, repoB, events := newWorkerLeaseFixture(t, provider)
	t.Cleanup(provider.finish)
	heartbeatFailure := errors.New("simulated heartbeat database failure")
	releaseHeartbeat := make(chan struct{})
	var releaseOnce sync.Once
	releaseHeartbeatNow := func() { releaseOnce.Do(func() { close(releaseHeartbeat) }) }
	t.Cleanup(releaseHeartbeatNow)
	failingRepo := &workerLeaseHeartbeatFailureRepository{
		JobRepository: cfg.Jobs,
		release:       releaseHeartbeat,
		err:           heartbeatFailure,
	}
	jobSvc := delegate_jobs.NewService(failingRepo)
	job := enqueueAndClaimWorkerLeaseJob(t, ctx, jobSvc, "job-heartbeat-failure", "worker-a", 3*time.Second)

	finished := make(chan error, 1)
	go func() {
		finished <- executeJob(ctx, cmd, cfg, jobSvc, job, 3*time.Second)
	}()
	waitWorkerLeaseSignal(t, provider.started, "provider start")
	releaseHeartbeatNow()
	cause := waitWorkerLeaseCause(t, provider.canceled)
	if !errors.Is(cause, heartbeatFailure) {
		t.Fatalf("provider cancellation cause = %v, want heartbeat failure", cause)
	}
	provider.finish()
	if err := waitWorkerLeaseResult(t, finished); !errors.Is(err, heartbeatFailure) {
		t.Fatalf("executeJob error = %v, want heartbeat failure", err)
	}

	got, err := delegate_jobs.NewService(repoB).Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get failed job: %v", err)
	}
	if got.State != string(project.DelegateJobFailed) {
		t.Fatalf("job state = %q, want failed", got.State)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.State != string(project.DelegateJobFailed) {
		t.Fatalf("heartbeat failure completion = %+v, want failed", event)
	}
}

func TestExecuteJobExternalCancellationStopsProviderAndCleansUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := newLeaseCancellationProvider()
	cfg, cmd, jobSvc, _, events := newWorkerLeaseFixture(t, provider)
	t.Cleanup(provider.finish)
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	job := enqueueAndClaimWorkerLeaseJob(t, context.Background(), jobSvc, "job-external-cancel", "worker-a", 3*time.Second)

	finished := make(chan error, 1)
	go func() {
		finished <- executeJob(ctx, cmd, cfg, jobSvc, job, 3*time.Second)
	}()
	waitWorkerLeaseSignal(t, provider.started, "provider start")
	tempDir := filepath.Join(home, "tmp", job.ID)
	if _, err := os.Stat(tempDir); err != nil {
		t.Fatalf("job temp dir was not created: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tempDir, "marker"), []byte("temporary"), 0o600); err != nil {
		t.Fatalf("write temp dir marker: %v", err)
	}

	cancel()
	cause := waitWorkerLeaseCause(t, provider.canceled)
	if !errors.Is(cause, context.Canceled) {
		t.Fatalf("provider cancellation cause = %v, want context.Canceled", cause)
	}
	provider.finish()
	if err := waitWorkerLeaseResult(t, finished); !errors.Is(err, context.Canceled) {
		t.Fatalf("executeJob error = %v, want context.Canceled", err)
	}

	got, err := jobSvc.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("get cancelled job: %v", err)
	}
	if got.State != string(project.DelegateJobFailed) {
		t.Fatalf("cancelled job state = %q, want failed", got.State)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.State != string(project.DelegateJobFailed) {
		t.Fatalf("cancelled job completion = %+v, want failed and not done", event)
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("job temp dir still exists after executeJob cleanup: %v", err)
	}
}

func TestExecuteJobCancellationWaitsForProviderReturn(t *testing.T) {
	ctx := context.Background()
	provider := newLeaseCancellationProvider()
	cfg, cmd, jobSvc, repoB, events := newWorkerLeaseFixture(t, provider)
	t.Cleanup(provider.finish)
	job := enqueueAndClaimWorkerLeaseJob(t, ctx, jobSvc, "job-cancel-request", "worker-a", 150*time.Millisecond)
	finished := make(chan error, 1)
	go func() { finished <- executeJob(ctx, cmd, cfg, jobSvc, job, 150*time.Millisecond) }()
	waitWorkerLeaseSignal(t, provider.started, "provider start")
	requested, err := delegate_jobs.NewService(repoB).RequestCancellation(ctx, job.ID, "")
	if err != nil || requested.State != project.DelegateJobCancelling || requested.AttemptID != job.AttemptID || requested.LeaseGeneration != job.LeaseGeneration {
		t.Fatalf("cancellation request = %+v, %v", requested, err)
	}
	if cause := waitWorkerLeaseCause(t, provider.canceled); !errors.Is(cause, delegate_jobs.ErrCancellationRequested) {
		t.Fatalf("provider cancellation cause = %v", cause)
	}
	beforeReturn, err := jobSvc.Get(ctx, job.ID)
	if err != nil || beforeReturn.State != string(project.DelegateJobCancelling) {
		t.Fatalf("job before provider return = %+v, %v", beforeReturn, err)
	}
	provider.finish()
	if err := waitWorkerLeaseResult(t, finished); err != nil {
		t.Fatalf("executeJob after confirmed cancellation = %v", err)
	}
	got, err := jobSvc.Get(ctx, job.ID)
	if err != nil || got.State != string(project.DelegateJobCancelled) {
		t.Fatalf("job after provider return = %+v, %v", got, err)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.State != string(project.DelegateJobCancelled) {
		t.Fatalf("cancellation completion = %+v", event)
	}
}

func TestRunContinuouslyDeadlineWaitsForRunnerCleanup(t *testing.T) {
	provider := newLeaseCancellationProvider()
	cfg, cmd, jobSvc, _, _ := newWorkerLeaseFixture(t, provider)
	t.Cleanup(provider.finish)
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	var output bytes.Buffer
	cmd.SetErr(&output)

	jobID := "job-shutdown-deadline"
	if err := jobSvc.Enqueue(context.Background(), &project.DelegateJob{
		ID: jobID, Role: "implementer", Provider: "mock", Model: "a-model", Task: "shutdown cleanup",
		RequireReviewApproval: new(bool),
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	completed := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		provider.finish()
		select {
		case <-completed:
		case <-time.After(5 * time.Second):
			t.Error("continuous worker did not stop during cleanup")
		}
	})
	go func() {
		defer close(completed)
		runDone <- runContinuously(ctx, context.Background(), cmd, cfg, jobSvc, newAdmissionGate(0, nil), 1, time.Minute, 100*time.Millisecond)
	}()
	waitWorkerLeaseSignal(t, provider.started, "worker provider start")
	tempDir := filepath.Join(home, "tmp", jobID)
	if _, err := os.Stat(tempDir); err != nil {
		t.Fatalf("job temp dir was not created: %v", err)
	}

	cancel()
	if cause := waitWorkerLeaseCause(t, provider.canceled); !errors.Is(cause, context.Canceled) {
		t.Fatalf("provider cancellation cause = %v, want context.Canceled", cause)
	}
	select {
	case err := <-runDone:
		t.Fatalf("runContinuously returned before provider and cleanup finished: %v", err)
	default:
	}
	active, err := jobSvc.Get(context.Background(), jobID)
	if err != nil || active.State != string(project.DelegateJobRunning) {
		t.Fatalf("active job before provider return = %+v, %v; want running", active, err)
	}
	if _, err := os.Stat(tempDir); err != nil {
		t.Fatalf("job temp dir closed before runner cleanup: %v", err)
	}

	provider.finish()
	err = waitWorkerLeaseResult(t, runDone)
	if !errors.Is(err, workerpool.ErrDrainDeadlineExceeded) {
		t.Fatalf("runContinuously error = %v, want ErrDrainDeadlineExceeded", err)
	}
	if !strings.Contains(output.String(), "worker shutdown grace expired; active jobs were asked to stop and cleanup completed") {
		t.Fatalf("shutdown output = %q, want explicit expired-grace message", output.String())
	}
	failed, err := jobSvc.Get(context.Background(), jobID)
	if err != nil || failed.State != string(project.DelegateJobFailed) {
		t.Fatalf("job after canceled execution = %+v, %v; want failed under existing policy", failed, err)
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("job temp dir remains after runContinuously returned: %v", err)
	}
}

func TestExecuteJobSuccessfulFlowPublishesCompletion(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg, cmd, jobSvc, _, events := newWorkerLeaseFixture(t, mock.New())
	job := enqueueAndClaimWorkerLeaseJob(t, ctx, jobSvc, "job-lease-success", "worker-a", time.Minute)

	if err := executeJob(ctx, cmd, cfg, jobSvc, job, time.Minute); err != nil {
		t.Fatalf("executeJob: %v", err)
	}
	got, err := jobSvc.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get completed job: %v", err)
	}
	if got.State != string(project.DelegateJobDone) {
		t.Fatalf("job state = %q, want done", got.State)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.State != string(project.DelegateJobDone) {
		t.Fatalf("successful completion = %+v, want done", event)
	}
}

func TestExecuteJobDoesNotCheckpointAfterLeaseExpires(t *testing.T) {
	ctx := context.Background()
	provider := &leaseCheckpointProvider{Provider: mock.New()}
	cfg, cmd, jobSvc, repoB, events := newWorkerLeaseFixture(t, provider)
	initWorkerGitWorkspace(t, cfg.WorkspaceDir)
	worktreeBase := t.TempDir()
	t.Setenv("PANDORX_WORKTREE_DIR", worktreeBase)
	job := enqueueAndClaimWorkerLeaseJob(t, ctx, jobSvc, "job-checkpoint-before", "worker-a", time.Hour)
	claimed := make(chan error, 1)
	provider.afterWrite = func(_ context.Context, _ string) {
		if err := repoB.Heartbeat(ctx, leaseOf(job), time.Now().UTC().Add(-time.Hour)); err != nil && !errors.Is(err, delegate_jobs.ErrLeaseLost) {
			t.Errorf("expire A lease: %v", err)
			claimed <- err
			return
		}
		_, err := delegate_jobs.NewService(repoB).Claim(ctx, "worker-b", time.Minute)
		claimed <- err
	}

	err := executeJob(ctx, cmd, cfg, jobSvc, job, time.Hour)
	if writeErr := provider.writeError(); writeErr != nil {
		t.Fatalf("provider could not create partial work: %v", writeErr)
	}
	var claimErr error
	select {
	case claimErr = <-claimed:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for worker B to inspect the expired lease")
	}
	if !errors.Is(claimErr, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("worker B claim after expired lease = %v, want ErrNoQueuedJob", claimErr)
	}
	if !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("executeJob error = %v, want ErrLeaseLost", err)
	}
	worktree := provider.workspaceDir()
	if worktree == "" {
		t.Fatal("provider did not record its worktree")
	}
	if _, err := os.Stat(filepath.Join(worktree, "lease-checkpoint.txt")); err != nil {
		t.Fatalf("partial worktree change was not preserved: %v", err)
	}
	if got := strings.TrimSpace(runWorkerGit(t, worktree, "status", "--porcelain")); got == "" {
		t.Fatal("worktree changes were checkpointed or removed after lease loss")
	}
	if got, err := jobSvc.Get(ctx, job.ID); err != nil || got.State != string(project.DelegateJobFailed) || got.ResultCode != "lease_expired_indeterminate" || got.LeaseGeneration != job.LeaseGeneration {
		t.Fatalf("expired job state = %+v, %v; want terminal indeterminate failure without a new generation", got, err)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event != nil {
		t.Fatalf("old worker emitted a terminal event: %+v", *event)
	}
}

func TestExecuteJobCancelsGitCheckpointWhenLeaseIsLost(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the deterministic Git command barrier uses a POSIX wrapper")
	}
	ctx := context.Background()
	provider := &leaseCheckpointProvider{Provider: mock.New()}
	cfg, cmd, jobSvc, repoB, events := newWorkerLeaseFixture(t, provider)
	initWorkerGitWorkspace(t, cfg.WorkspaceDir)
	worktreeBase := t.TempDir()
	t.Setenv("PANDORX_WORKTREE_DIR", worktreeBase)
	started, release := installCheckpointGitBarrier(t)
	defer func() { _ = os.WriteFile(release, nil, 0o600) }()
	job := enqueueAndClaimWorkerLeaseJob(t, ctx, jobSvc, "job-checkpoint-during", "worker-a", 600*time.Millisecond)

	finished := make(chan error, 1)
	go func() { finished <- executeJob(ctx, cmd, cfg, jobSvc, job, 600*time.Millisecond) }()
	waitForFile(t, started, "Git checkpoint start")
	if err := repoB.Heartbeat(ctx, leaseOf(job), time.Now().UTC().Add(-time.Hour)); err != nil && !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("expire A lease: %v", err)
	}
	if _, err := delegate_jobs.NewService(repoB).Claim(ctx, "worker-b", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("worker B claim after expired lease = %v, want ErrNoQueuedJob", err)
	}
	if err := waitWorkerLeaseResult(t, finished); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("executeJob error = %v, want ErrLeaseLost", err)
	}
	worktree := provider.workspaceDir()
	if _, err := os.Stat(filepath.Join(worktree, "lease-checkpoint.txt")); err != nil {
		t.Fatalf("partial worktree change was not preserved: %v", err)
	}
	if got := strings.TrimSpace(runWorkerGit(t, worktree, "status", "--porcelain")); got == "" {
		t.Fatal("worktree changes were removed after checkpoint cancellation")
	}
	if got, err := jobSvc.Get(ctx, job.ID); err != nil || got.State != string(project.DelegateJobFailed) || got.ResultCode != "lease_expired_indeterminate" || got.LeaseGeneration != job.LeaseGeneration {
		t.Fatalf("expired job state = %+v, %v; want terminal indeterminate failure without a new generation", got, err)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event != nil {
		t.Fatalf("old worker emitted a terminal event: %+v", *event)
	}
}

func TestExecuteJobFailsWhenGitCheckpointTimesOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the deterministic Git command barrier uses a POSIX wrapper")
	}
	ctx := context.Background()
	provider := &leaseCheckpointProvider{Provider: mock.New()}
	cfg, cmd, jobSvc, repoB, events := newWorkerLeaseFixture(t, provider)
	initWorkerGitWorkspace(t, cfg.WorkspaceDir)
	worktreeBase := t.TempDir()
	t.Setenv("PANDORX_WORKTREE_DIR", worktreeBase)
	started, release := installCheckpointGitBarrier(t)
	releaseCheckpoint := func() { _ = os.WriteFile(release, nil, 0o600) }
	t.Cleanup(releaseCheckpoint)
	job := enqueueAndClaimWorkerLeaseJob(t, ctx, jobSvc, "job-checkpoint-timeout", "worker-a", 3*time.Second)

	finished := make(chan error, 1)
	go func() { finished <- executeJob(ctx, cmd, cfg, jobSvc, job, 3*time.Second) }()
	waitForFile(t, started, "Git checkpoint start")

	// The heartbeat must keep the lease valid while Git remains blocked.
	time.Sleep(4 * time.Second)
	if reclaimed, err := delegate_jobs.NewService(repoB).Claim(ctx, "worker-b", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) || reclaimed != nil {
		t.Fatalf("another worker claimed the job while checkpoint Git was blocked: job=%+v err=%v", reclaimed, err)
	}

	var executeErr error
	select {
	case executeErr = <-finished:
	case <-time.After(worktreeCleanupTimeout + 5*time.Second):
		releaseCheckpoint()
		select {
		case executeErr = <-finished:
		case <-time.After(5 * time.Second):
			t.Fatal("executeJob stayed blocked after releasing Git checkpoint")
		}
		t.Fatalf("executeJob did not bound the blocked Git checkpoint; returned %v", executeErr)
	}
	releaseCheckpoint()
	if !errors.Is(executeErr, context.DeadlineExceeded) {
		t.Fatalf("executeJob error = %v, want checkpoint timeout", executeErr)
	}
	if errors.Is(executeErr, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("checkpoint timeout replaced lease state: %v", executeErr)
	}

	got, err := jobSvc.Get(ctx, job.ID)
	if err != nil {
		t.Fatalf("get timed out job: %v", err)
	}
	if got.State != string(project.DelegateJobFailed) {
		t.Fatalf("job state = %q, want failed after partial checkpoint", got.State)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.State != string(project.DelegateJobFailed) {
		t.Fatalf("timeout completion = %+v, want failed", event)
	}
	worktree := provider.workspaceDir()
	if worktree == "" {
		t.Fatal("provider did not record its worktree")
	}
	worktreeArtifacts := filepath.Join(cfg.WorkspaceDir, ".pandorx", "worktrees")
	if _, err := os.Stat(filepath.Join(worktreeArtifacts, job.ID+".patch")); err != nil {
		t.Fatalf("partial checkpoint was not preserved: %v", err)
	}
	branch, err := os.ReadFile(filepath.Join(worktreeArtifacts, job.ID+".branch"))
	if err != nil {
		t.Fatalf("read preserved worktree branch: %v", err)
	}
	if got := strings.TrimSpace(runWorkerGit(t, cfg.WorkspaceDir, "show", strings.TrimSpace(string(branch))+":lease-checkpoint.txt")); got != "partial work" {
		t.Fatalf("preserved checkpoint content = %q, want partial work", got)
	}
}

func initWorkerGitWorkspace(t *testing.T, workspace string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(workspace, ".gitignore"), []byte(".pandorx/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "user.name", "Pandorx Test"},
		{"config", "user.email", "test@pandorx.local"},
		{"add", ".gitignore"},
		{"commit", "-q", "-m", "initial"},
	} {
		runWorkerGit(t, workspace, args...)
	}
}

func runWorkerGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func installCheckpointGitBarrier(t *testing.T) (started, release string) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	started = filepath.Join(dir, "started")
	release = filepath.Join(dir, "release")
	wrapper := filepath.Join(dir, "git")
	script := fmt.Sprintf(`#!/bin/sh
checkpoint=0
for arg do
  if [ "$arg" = "commit" ]; then checkpoint=1; fi
done
if [ "$checkpoint" = 1 ] && [ ! -e %q ]; then
  : > %q
  while [ ! -e %q ]; do sleep 0.01; done
fi
exec %q "$@"
`, started, started, release, realGit)
	if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return started, release
}

func waitForFile(t *testing.T, path, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

type leaseCheckpointProvider struct {
	*mock.Provider
	mu         sync.Mutex
	worktree   string
	writeErr   error
	afterWrite func(context.Context, string)
	once       sync.Once
}

func (p *leaseCheckpointProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.once.Do(func() {
		p.mu.Lock()
		p.worktree = req.WorkspaceDir
		callback := p.afterWrite
		p.mu.Unlock()
		if err := os.MkdirAll(req.WorkspaceDir, 0o755); err != nil {
			p.mu.Lock()
			p.writeErr = err
			p.mu.Unlock()
			return
		}
		if err := os.WriteFile(filepath.Join(req.WorkspaceDir, "lease-checkpoint.txt"), []byte("partial work\n"), 0o600); err != nil {
			p.mu.Lock()
			p.writeErr = err
			p.mu.Unlock()
			return
		}
		if callback != nil {
			callback(ctx, req.WorkspaceDir)
		}
	})
	return p.Provider.Complete(ctx, req)
}

func (p *leaseCheckpointProvider) workspaceDir() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.worktree
}

func (p *leaseCheckpointProvider) writeError() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.writeErr
}

func newWorkerLeaseFixture(t *testing.T, provider run_flow.Provider) (orchdelegation.Config, *cobra.Command, *delegate_jobs.Service, *projectsqlite.DelegateJobRepositorySQLite, *workerLeaseEventSink) {
	t.Helper()
	ctx := context.Background()
	workspace := t.TempDir()
	t.Setenv("HOME", filepath.Join(workspace, "home"))
	t.Chdir(workspace)
	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	profiles, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open profiles database: %v", err)
	}
	for _, id := range []string{"implementer", "reviewer"} {
		if err := profiles.RegisterAgentProfile(ctx, governance.AgentProfile{
			ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "lease integration fixture",
		}); err != nil {
			_ = profiles.Close()
			t.Fatalf("register %s profile: %v", id, err)
		}
	}
	if err := profiles.Close(); err != nil {
		t.Fatalf("close profiles database: %v", err)
	}

	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeConfig, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: workspace, Providers: []run_flow.Provider{provider}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build delegation config: %v", err)
	}
	t.Cleanup(closeConfig)
	cfg.Authorization = allowAuth{}
	events := &workerLeaseEventSink{}
	cfg.Events = events

	secondDB, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open second worker database connection: %v", err)
	}
	t.Cleanup(func() { _ = secondDB.Close() })
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(secondDB.DB)
	return cfg, cmd, delegate_jobs.NewService(cfg.Jobs), repoB, events
}

func enqueueAndClaimWorkerLeaseJob(t *testing.T, ctx context.Context, service *delegate_jobs.Service, id, owner string, leaseTTL time.Duration) *project.DelegateJob {
	t.Helper()
	if err := service.Enqueue(ctx, &project.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "a-model", Task: "exercise worker lease", RequireReviewApproval: new(bool),
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	job, err := service.Claim(ctx, owner, leaseTTL)
	if err != nil {
		t.Fatalf("claim as %s: %v", owner, err)
	}
	return job
}

type workerLeaseHeartbeatFailureRepository struct {
	delegate_jobs.JobRepository
	release <-chan struct{}
	err     error
}

func (r *workerLeaseHeartbeatFailureRepository) StartAttempt(ctx context.Context, lease delegate_jobs.Lease, startedAt time.Time) error {
	lifecycle, ok := r.JobRepository.(delegate_jobs.AttemptLifecycleRepository)
	if !ok {
		return delegate_jobs.ErrAttemptLifecycleUnavailable
	}
	return lifecycle.StartAttempt(ctx, lease, startedAt)
}

func (r *workerLeaseHeartbeatFailureRepository) Heartbeat(context.Context, delegate_jobs.Lease, time.Time) error {
	<-r.release
	return r.err
}

type leaseCancellationProvider struct {
	started    chan struct{}
	canceled   chan error
	finishCh   chan struct{}
	finishOnce sync.Once
}

func newLeaseCancellationProvider() *leaseCancellationProvider {
	return &leaseCancellationProvider{
		started: make(chan struct{}, 1), canceled: make(chan error, 1), finishCh: make(chan struct{}),
	}
}

func (*leaseCancellationProvider) Name() string { return "mock" }

func (p *leaseCancellationProvider) Complete(ctx context.Context, _ run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.started <- struct{}{}
	<-ctx.Done()
	cause := context.Cause(ctx)
	p.canceled <- cause
	<-p.finishCh
	return run_flow.ProviderResponse{}, cause
}

func (*leaseCancellationProvider) CountChangedLines(string, string) int { return 0 }

func (p *leaseCancellationProvider) finish() {
	p.finishOnce.Do(func() { close(p.finishCh) })
}

type workerLeaseEventSink struct {
	mu     sync.Mutex
	events []run_flow.Event
}

func (s *workerLeaseEventSink) Emit(event run_flow.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
}

func (s *workerLeaseEventSink) snapshot() []run_flow.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]run_flow.Event(nil), s.events...)
}

func workerLeaseCompletion(events []run_flow.Event, jobID string) *run_flow.Event {
	for _, event := range events {
		if event.JobID == jobID && event.Step == run_flow.EventStepJob && event.Phase == run_flow.EventPhaseEnd {
			return &event
		}
	}
	return nil
}

func waitWorkerLeaseSignal(t *testing.T, signal <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func waitWorkerLeaseCause(t *testing.T, causes <-chan error) error {
	t.Helper()
	select {
	case cause := <-causes:
		return cause
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for provider cancellation")
		return nil
	}
}

func waitWorkerLeaseResult(t *testing.T, results <-chan error) error {
	t.Helper()
	select {
	case err := <-results:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for executeJob")
		return fmt.Errorf("executeJob timed out")
	}
}

func TestExecuteJobBudgetExhaustionIsTerminalWithoutRetry(t *testing.T) {
	ctx := context.Background()
	cfg, cmd, jobSvc, _, events := newWorkerLeaseFixture(t, mock.New())
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{
		ID: "job-budget", Role: "implementer", Provider: "mock", Model: "a-model",
		Task: "stop before spending", MaxAttempts: 4, MaxTokens: 1, RequireReviewApproval: new(bool),
	}); err != nil {
		t.Fatal(err)
	}
	job, err := jobSvc.Claim(ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := executeJob(ctx, cmd, cfg, jobSvc, job, time.Minute); err == nil {
		t.Fatal("an exhausted budget returned no error")
	}
	stored, err := jobSvc.Get(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != string(project.DelegateJobFailed) || stored.ResultCode != sdomain.ExecutionBudgetExceededResultCode ||
		stored.RetryCount != 0 || stored.LineageID == "" {
		t.Fatalf("stored job = %+v, want a terminal budget failure without retry and its lineage", stored)
	}
	if lineage, err := cfg.Sink.Load(ctx, stored.LineageID); err != nil || lineage == nil || lineage.State != sdomain.StateEscalated {
		t.Fatalf("lineage = %+v, err = %v; want the work preserved escalated", lineage, err)
	}
	if event := workerLeaseCompletion(events.snapshot(), job.ID); event == nil || event.ResultCode != sdomain.ExecutionBudgetExceededResultCode {
		t.Fatalf("completion event = %+v, want the budget result code", event)
	}
}
