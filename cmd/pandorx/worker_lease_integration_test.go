package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestExecuteJobLeaseLossCancelsProviderAndPreservesNewOwner(t *testing.T) {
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

	// Expire A's fenced lease, then let an independent SQLite connection reclaim
	// it before A's provider is allowed to return.
	if err := repoB.Heartbeat(ctx, leaseOf(jobA), time.Now().UTC().Add(-time.Hour)); err != nil && !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("expire A lease: %v", err)
	}
	jobSvcB := delegate_jobs.NewService(repoB)
	jobB, err := jobSvcB.Claim(ctx, "worker-b", time.Minute)
	if err != nil {
		t.Fatalf("worker B claim: %v", err)
	}
	if jobB.ID != jobA.ID || jobB.LeaseGeneration <= jobA.LeaseGeneration {
		t.Fatalf("B did not reclaim A's job with a new generation: A=%+v B=%+v", jobA, jobB)
	}

	cause := waitWorkerLeaseCause(t, provider.canceled)
	if !errors.Is(cause, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("provider cancellation cause = %v, want ErrLeaseLost", cause)
	}
	provider.finish()
	if err := waitWorkerLeaseResult(t, finished); !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("executeJob error = %v, want ErrLeaseLost", err)
	}

	got, err := jobSvcB.Get(ctx, jobB.ID)
	if err != nil {
		t.Fatalf("get B's job: %v", err)
	}
	if got.State != string(project.DelegateJobRunning) || got.ClaimedBy != "worker-b" || got.LeaseGeneration != jobB.LeaseGeneration {
		t.Fatalf("A changed B's ownership: got %+v, B had %+v", got, jobB)
	}
	if got.Output != jobB.Output || got.LineageID != jobB.LineageID || got.Error != jobB.Error || !got.FinishedAt.Equal(jobB.FinishedAt) {
		t.Fatalf("A published a result over B's job: got %+v, B had %+v", got, jobB)
	}
	if event := workerLeaseCompletion(events.snapshot(), jobA.ID); event != nil {
		t.Fatalf("A published a terminal job event: %+v", *event)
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
