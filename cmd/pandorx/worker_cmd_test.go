package main

import (
	"context"
	"errors"
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	orchdelegate "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/workerpool"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestWorkerConfigFlagDefaults(t *testing.T) {
	cmd := newWorkerCmd()
	tests := []struct {
		name string
		want string
	}{
		{name: "once", want: "false"},
		{name: "concurrency", want: "auto"},
		{name: "max-queued", want: "0"},
		{name: "lease", want: "30m0s"},
		{name: "queue-ttl", want: "30m0s"},
		{name: "shutdown-grace", want: "30s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flag := cmd.Flags().Lookup(tt.name)
			if flag == nil {
				t.Fatalf("flag --%s is not registered", tt.name)
			}
			if flag.DefValue != tt.want {
				t.Fatalf("--%s default = %q, want %q", tt.name, flag.DefValue, tt.want)
			}
		})
	}
}

// TestCapWorkerConcurrency pins S7: the shared global limit is a ceiling for
// every process, and a local flag can only lower it.
func TestCapWorkerConcurrency(t *testing.T) {
	cases := []struct {
		concurrency, globalLimit, want int
	}{
		{5, 0, 5},
		{5, 2, 2},
		{2, 5, 2},
		{1, 1, 1},
	}
	for _, tc := range cases {
		if got := capWorkerConcurrency(tc.concurrency, tc.globalLimit); got != tc.want {
			t.Fatalf("capWorkerConcurrency(%d, %d) = %d, want %d", tc.concurrency, tc.globalLimit, got, tc.want)
		}
	}
}

func TestWorkerEnqueueClaimCycle(t *testing.T) {
	db, err := platsqlite.Open(":memory:")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	svc := delegate_jobs.NewService(repo)
	ctx := context.Background()
	if err := svc.Enqueue(ctx, &project.DelegateJob{ID: "job-cyc", Role: "implementer", Provider: "mock", Model: "m", Task: "x"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := svc.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.State != "running" {
		t.Fatalf("state %q", claimed.State)
	}
	if err := svc.Complete(ctx, leaseOf(claimed), "lin-1", "step-1", "out", time.Now().UTC()); err != nil {
		t.Fatalf("complete: %v", err)
	}
	got, _ := svc.Get(ctx, claimed.ID)
	if got.State != "done" || got.LineageID != "lin-1" {
		t.Fatalf("got %+v", got)
	}
}

func TestWorkerRetryDecisionUsesInjectedJitter(t *testing.T) {
	job := &project.DelegateJob{MaxAttempts: 4, RetryCount: 1}
	called := false
	decision := workerRetryDecision(job, project.DelegateRecoveryCauseTransientBeforeEffect, func(delay time.Duration) time.Duration {
		called = true
		return delay / 2
	})
	if !called {
		t.Fatal("retry decision did not use the injected jitter")
	}
	if !decision.Retry || decision.NextRetryOrdinal != 2 || decision.Delay != time.Second {
		t.Fatalf("retry decision = %+v, want second retry with 1s jittered delay", decision)
	}
}

func TestWorkerRetryJitterIsBounded(t *testing.T) {
	if got := workerRetryJitter(0); got != 0 {
		t.Fatalf("zero-delay jitter = %s, want 0", got)
	}
	const maxDelay = time.Second
	for i := 0; i < 100; i++ {
		if got := workerRetryJitter(maxDelay); got < 0 || got > maxDelay {
			t.Fatalf("jitter delay = %s, want within [0, %s]", got, maxDelay)
		}
	}
}

func TestWorkerExecuteJobUnauthorizedFails(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(work)
	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	{
		sink, err := orchsqlite.Open(dbPath)
		if err != nil {
			t.Fatalf("open: %v", err)
		}
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}
	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: work, Providers: []run_flow.Provider{mock.New()}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = denyAuth{}
	jobSvc := delegate_jobs.NewService(cfg.Jobs)
	job := &project.DelegateJob{ID: "job-unauth", Role: "implementer", Task: "x", State: "running", ClaimedBy: "w"}
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{ID: "job-unauth", Role: "implementer", Task: "x"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	job = claimed
	err = executeJob(ctx, cmd, cfg, jobSvc, job, time.Minute)
	if err == nil {
		t.Fatal("expected unauthorized failure")
	}
	_ = jobSvc.Fail(ctx, leaseOf(job), err.Error(), time.Now().UTC())
	got, _ := jobSvc.Get(ctx, job.ID)
	if got.State != "failed" {
		t.Fatalf("state %q", got.State)
	}
}

type mockWriter struct{}

func (m *mockWriter) Write(p []byte) (int, error) { return len(p), nil }

type denyAuth struct{}

func (denyAuth) DelegationAllowed(context.Context) (bool, error) { return false, nil }

func TestWorkerBackgroundThenExecuteMatchesSync(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(work)
	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	{
		sink, _ := orchsqlite.Open(dbPath)
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}
	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: work, Providers: []run_flow.Provider{mock.New()}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}
	cfg.AllowModelOverride = true
	override := &countingProvider{inner: mock.New()}
	cfg.Providers["alternate"] = override
	cfg.WorkspaceDir = work

	// Enqueue in background.
	out, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{Role: "implementer", Task: "same task", RequireReviewApproval: new(bool), Model: "alternate/vendor/model", Background: true})
	if err != nil {
		t.Fatalf("background: %v", err)
	}
	if out.JobID == "" || out.State != "queued" {
		t.Fatalf("background out %+v", out)
	}
	// Claim and execute via worker path.
	jobSvc := delegate_jobs.NewService(cfg.Jobs)
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %+v", err, claimed)
	}
	if claimed.ID != out.JobID {
		t.Fatalf("claimed id %q vs job %q", claimed.ID, out.JobID)
	}
	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
		t.Fatalf("execute: %v", err)
	}
	done, err := jobSvc.Get(ctx, claimed.ID)
	if err != nil || done.State != "done" || done.LineageID == "" {
		t.Fatalf("done %+v err %v", done, err)
	}
	if done.Role != out.Role || done.Provider != out.Provider || done.Model != out.Model {
		t.Fatalf("done role/provider/model=%q/%q/%q want %q/%q/%q", done.Role, done.Provider, done.Model, out.Role, out.Provider, out.Model)
	}
	if override.calls != 1 {
		t.Fatalf("queued provider calls = %d, want 1", override.calls)
	}
	// Compare with sync execution of same task: the mock is deterministic,
	// so the background-executed job must seal the same output the sync
	// path produces for the same input (S5).
	syncOut, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{Role: "implementer", Task: "same task", RequireReviewApproval: new(bool), Model: "alternate/vendor/model", Background: false})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if syncOut.Output == "" || done.Output == "" {
		t.Fatal("outputs empty")
	}
	if done.Output != syncOut.Output {
		t.Fatalf("background output %q != sync output %q", done.Output, syncOut.Output)
	}
	if syncOut.Role != done.Role || syncOut.Provider != done.Provider || syncOut.Model != done.Model {
		t.Fatalf("sync/background identity differs: sync %+v done %+v", syncOut, done)
	}
}

type allowAuth struct{}

func (allowAuth) DelegationAllowed(context.Context) (bool, error) { return true, nil }

// recordingEvents is a run_flow.EventSink that records every event for
// WU4: the worker must emit the progress events of the run.
type recordingEvents struct {
	events []run_flow.Event
}

func (r *recordingEvents) Emit(e run_flow.Event) { r.events = append(r.events, e) }

func TestWorkerExecuteEmitsProgressEvents(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(work)
	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	{
		sink, _ := orchsqlite.Open(dbPath)
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}
	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: work, Providers: []run_flow.Provider{mock.New()}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}
	cfg.WorkspaceDir = work
	rec := &recordingEvents{}
	cfg.Events = rec

	out, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{Role: "implementer", Task: "emit events", Background: true})
	if err != nil {
		t.Fatalf("background: %v", err)
	}
	jobSvc := delegate_jobs.NewService(cfg.Jobs)
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil || claimed.ID != out.JobID {
		t.Fatalf("claim: %v %+v", err, claimed)
	}
	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
		t.Fatalf("execute: %v", err)
	}
	done, _ := jobSvc.Get(ctx, claimed.ID)
	if done.LineageID == "" {
		t.Fatal("no lineage sealed")
	}
	if len(rec.events) == 0 {
		t.Fatal("executeJob emitted no progress events")
	}
	for _, e := range rec.events {
		if e.LineageID != done.LineageID {
			t.Fatalf("event lineage %q != job lineage %q", e.LineageID, done.LineageID)
		}
	}
}

func TestDelegateBackgroundNoticeTracksRunner(t *testing.T) {
	tests := []struct {
		name       string
		runnerLive bool
		wantNotice bool
	}{
		{name: "no runner says waiting", runnerLive: false, wantNotice: true},
		{name: "running job means runner alive", runnerLive: true, wantNotice: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			work := t.TempDir()
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Chdir(work)
			dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
			{
				sink, _ := orchsqlite.Open(dbPath)
				for _, id := range []string{"implementer", "reviewer"} {
					_ = sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
				}
				_ = sink.Close()
			}
			cmd := &cobra.Command{}
			cmd.SetErr(&mockWriter{})
			cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
				DBPath: dbPath, WorkspaceDir: work, Providers: []run_flow.Provider{mock.New()}, WarnPrefix: "test",
			})
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			defer closeFn()
			cfg.Authorization = allowAuth{}
			cfg.WorkspaceDir = work

			first, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{Role: "implementer", Task: "first", Background: true})
			if err != nil {
				t.Fatalf("first background: %v", err)
			}
			if first.Notice == "" {
				t.Fatal("first enqueue without any runner must warn about waiting for runner")
			}
			if tc.runnerLive {
				jobSvc := delegate_jobs.NewService(cfg.Jobs)
				if _, err := jobSvc.Claim(ctx, "w", time.Minute); err != nil {
					t.Fatalf("claim first to simulate a live runner: %v", err)
				}
				second, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{Role: "implementer", Task: "second", Background: true})
				if err != nil {
					t.Fatalf("second background: %v", err)
				}
				if second.Notice != "" {
					t.Fatalf("with a running job the notice must be empty, got %q", second.Notice)
				}
			}
		})
	}
}

func TestWorkerBackgroundInheritsTicketBudget(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(work)
	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	{
		sink, _ := orchsqlite.Open(dbPath)
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}
	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: work, Providers: []run_flow.Provider{mock.New()}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}
	cfg.WorkspaceDir = work

	if _, err := cfg.Board.Record(ctx, &project.WorkLogEntry{
		ID: "wl-budget", Kind: project.WorkKindTask, Title: "budgeted work",
		Status: project.WorkStatusOpen, Role: "implementer",
		CorrectionBudgetLines: 42,
	}); err != nil {
		t.Fatalf("record ticket: %v", err)
	}
	out, err := orchdelegation.DelegationService(cfg).Execute(ctx, orchdelegate.Request{Role: "implementer", Task: "budgeted task", Ticket: "wl-budget", Background: true})
	if err != nil {
		t.Fatalf("background: %v", err)
	}
	if out.TicketID != "wl-budget" {
		t.Fatalf("ticket_id=%q want wl-budget", out.TicketID)
	}
	jobSvc := delegate_jobs.NewService(cfg.Jobs)
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %+v", err, claimed)
	}
	if claimed.TicketID != "wl-budget" {
		t.Fatalf("job ticket=%q want wl-budget", claimed.TicketID)
	}
	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
		t.Fatalf("execute: %v", err)
	}
	done, _ := jobSvc.Get(ctx, claimed.ID)
	lineage, err := cfg.Sink.Load(ctx, done.LineageID)
	if err != nil {
		t.Fatalf("load lineage: %v", err)
	}
	if lineage.CorrectionBudgetLines != 42 {
		t.Fatalf("lineage budget=%d want the 42 of the ticket", lineage.CorrectionBudgetLines)
	}
}

type blockingProvider struct {
	started chan struct{}
	release chan struct{}
	inner   run_flow.Provider
	mu      sync.Mutex
	active  int
	max     int
}

func (b *blockingProvider) Name() string { return "mock" }
func (b *blockingProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	b.mu.Lock()
	b.active++
	if b.active > b.max {
		b.max = b.active
	}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.active--
		b.mu.Unlock()
	}()
	select {
	case b.started <- struct{}{}:
	default:
	}
	select {
	case <-b.release:
	case <-ctx.Done():
		return run_flow.ProviderResponse{}, ctx.Err()
	}
	return b.inner.Complete(ctx, req)
}
func (b *blockingProvider) CountChangedLines(orig, corr string) int {
	return b.inner.CountChangedLines(orig, corr)
}

func (b *blockingProvider) concurrency() (active, max int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active, b.max
}

func newWorkerTestHarness(t *testing.T, provider run_flow.Provider) (*cobra.Command, orchdelegation.Config, *delegate_jobs.Service) {
	t.Helper()
	ctx := context.Background()
	work := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Chdir(work)
	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	sink, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open profile database: %v", err)
	}
	for _, id := range []string{"implementer", "reviewer"} {
		if err := sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"}); err != nil {
			t.Fatalf("register %s profile: %v", id, err)
		}
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("close profile database: %v", err)
	}
	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: work, Providers: []run_flow.Provider{provider}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build worker config: %v", err)
	}
	t.Cleanup(closeFn)
	cfg.Authorization = allowAuth{}
	cfg.WorkspaceDir = work
	return cmd, cfg, delegate_jobs.NewService(cfg.Jobs)
}

type claimPausingRepository struct {
	delegate_jobs.JobRepository
	pauseAt int32
	calls   atomic.Int32
	entered chan struct{}
	release <-chan struct{}
}

func (r *claimPausingRepository) Claim(ctx context.Context, claimedBy string, leaseTTL time.Duration) (*project.DelegateJob, error) {
	if r.calls.Add(1) == r.pauseAt {
		select {
		case r.entered <- struct{}{}:
		default:
		}
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return r.JobRepository.Claim(ctx, claimedBy, leaseTTL)
}

func (r *claimPausingRepository) StartAttempt(ctx context.Context, lease delegate_jobs.Lease, startedAt time.Time) error {
	lifecycle, ok := r.JobRepository.(delegate_jobs.AttemptLifecycleRepository)
	if !ok {
		return delegate_jobs.ErrAttemptLifecycleUnavailable
	}
	return lifecycle.StartAttempt(ctx, lease, startedAt)
}

func TestWorkerRunOnceAdmissionConcurrency(t *testing.T) {
	for _, capacity := range []int{1, 3} {
		t.Run(fmt.Sprintf("capacity_%d", capacity), func(t *testing.T) {
			jobCount := 2*capacity + 1
			provider := &blockingProvider{started: make(chan struct{}, jobCount), release: make(chan struct{}), inner: mock.New()}
			cmd, cfg, jobSvc := newWorkerTestHarness(t, provider)
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			var releaseOnce sync.Once
			releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
			t.Cleanup(releaseProvider)

			for i := 0; i < jobCount; i++ {
				id := fmt.Sprintf("job-capacity-%d", i)
				if err := jobSvc.Enqueue(context.Background(), &project.DelegateJob{ID: id, RequireReviewApproval: new(bool), Role: "implementer", Task: id}); err != nil {
					t.Fatalf("enqueue %s: %v", id, err)
				}
			}

			var memoryMu sync.Mutex
			free := int64(0)
			held := make(chan int, 1)
			var gate *admissionGate
			gate = newAdmissionGate(mib, func() (int64, error) {
				memoryMu.Lock()
				available := free
				memoryMu.Unlock()
				if available < mib {
					select {
					case held <- gate.running:
					default:
					}
				}
				return available, nil
			})
			gate.pollEvery = time.Millisecond

			runDone := make(chan error, 1)
			go func() { runDone <- runOnce(ctx, cmd, cfg, jobSvc, gate, capacity, time.Minute) }()
			select {
			case <-provider.started:
			case <-time.After(5 * time.Second):
				t.Fatal("worker did not start a provider call")
			}

			if capacity > 1 {
				select {
				case reserved := <-held:
					if reserved < 1 {
						t.Fatalf("memory hold observed with %d reserved slots, want at least 1", reserved)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("worker did not hold admission while memory was below reserve")
				}
				queued, err := jobSvc.CountQueued(ctx)
				if err != nil || queued != jobCount-1 {
					t.Fatalf("queued during memory hold = %d, %v; want %d", queued, err, jobCount-1)
				}
				memoryMu.Lock()
				free = 2 * mib
				memoryMu.Unlock()
				for i := 1; i < capacity; i++ {
					select {
					case <-provider.started:
					case <-time.After(5 * time.Second):
						t.Fatalf("only %d of %d provider calls started", i, capacity)
					}
				}
			}

			active, max := provider.concurrency()
			if active != capacity || max != capacity {
				t.Fatalf("blocked provider concurrency active=%d max=%d, want both %d", active, max, capacity)
			}
			queued, err := jobSvc.CountQueued(ctx)
			if err != nil || queued != jobCount-capacity {
				t.Fatalf("queued at saturation = %d, %v; want %d", queued, err, jobCount-capacity)
			}

			releaseProvider()
			select {
			case err := <-runDone:
				if err != nil {
					t.Fatalf("runOnce: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("runOnce did not drain the queue")
			}
			for i := 0; i < jobCount; i++ {
				id := fmt.Sprintf("job-capacity-%d", i)
				job, err := jobSvc.Get(ctx, id)
				if err != nil || job.State != "done" {
					t.Errorf("job %s state = %v, %v; want done", id, job, err)
				}
			}
			_, max = provider.concurrency()
			if max > capacity {
				t.Fatalf("max provider concurrency = %d, exceeds capacity %d", max, capacity)
			}
		})
	}
}

func TestWorkerAdmissionReservationPrecedesClaim(t *testing.T) {
	provider := &blockingProvider{started: make(chan struct{}, 2), release: make(chan struct{}), inner: mock.New()}
	cmd, cfg, jobSvc := newWorkerTestHarness(t, provider)
	for _, id := range []string{"job-reserve-1", "job-reserve-2"} {
		if err := jobSvc.Enqueue(context.Background(), &project.DelegateJob{ID: id, RequireReviewApproval: new(bool), Role: "implementer", Task: id}); err != nil {
			t.Fatalf("enqueue %s: %v", id, err)
		}
	}
	claimRelease := make(chan struct{})
	var claimReleaseOnce sync.Once
	unpauseClaim := func() { claimReleaseOnce.Do(func() { close(claimRelease) }) }
	t.Cleanup(unpauseClaim)
	claimEntered := make(chan struct{}, 1)
	observedJobs := delegate_jobs.NewService(&claimPausingRepository{
		JobRepository: cfg.Jobs, pauseAt: 2, entered: claimEntered, release: claimRelease,
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var providerReleaseOnce sync.Once
	releaseProvider := func() { providerReleaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(releaseProvider)

	var memoryMu sync.Mutex
	free := int64(0)
	held := make(chan int, 1)
	var gate *admissionGate
	gate = newAdmissionGate(mib, func() (int64, error) {
		memoryMu.Lock()
		available := free
		memoryMu.Unlock()
		if available < mib {
			select {
			case held <- gate.running:
			default:
			}
		}
		return available, nil
	})
	gate.pollEvery = time.Millisecond
	runDone := make(chan error, 1)
	go func() { runDone <- runOnce(ctx, cmd, cfg, observedJobs, gate, 2, time.Minute) }()
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("first provider call did not start")
	}
	select {
	case reserved := <-held:
		if reserved != 1 {
			t.Fatalf("held admission observed %d running reservations, want 1", reserved)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("second worker did not wait for memory admission")
	}
	if queued, err := jobSvc.CountQueued(ctx); err != nil || queued != 1 {
		t.Fatalf("queued while admission held = %d, %v; want 1", queued, err)
	}
	memoryMu.Lock()
	free = 2 * mib
	memoryMu.Unlock()
	select {
	case <-claimEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("second claim was not reached after admission opened")
	}
	gate.mu.Lock()
	reserved := gate.running
	gate.mu.Unlock()
	if reserved != 2 {
		t.Fatalf("reservations at Claim entry = %d, want 2", reserved)
	}
	if queued, err := jobSvc.CountQueued(ctx); err != nil || queued != 1 {
		t.Fatalf("queued while Claim is paused = %d, %v; want 1", queued, err)
	}
	unpauseClaim()
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("second provider call did not start after claim")
	}
	if active, max := provider.concurrency(); active != 2 || max != 2 {
		t.Fatalf("provider concurrency active=%d max=%d, want 2", active, max)
	}
	releaseProvider()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("runOnce: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("runOnce did not finish")
	}
	for _, id := range []string{"job-reserve-1", "job-reserve-2"} {
		job, err := jobSvc.Get(ctx, id)
		if err != nil || job.State != "done" {
			t.Errorf("job %s state = %v, %v; want done", id, job, err)
		}
	}
}

func TestWorkerRunOnceContinuousDrain(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(work)
	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	{
		sink, _ := orchsqlite.Open(dbPath)
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}

	started := make(chan struct{}, 10)
	release := make(chan struct{})
	bp := &blockingProvider{started: started, release: release, inner: mock.New()}

	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: work, Providers: []run_flow.Provider{bp}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}
	cfg.WorkspaceDir = work

	jobSvc := delegate_jobs.NewService(cfg.Jobs)

	// Enqueue initial job
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{ID: "job-drain-1", RequireReviewApproval: new(bool), Role: "implementer", Task: "task 1"}); err != nil {
		t.Fatalf("enqueue 1: %v", err)
	}

	runDone := make(chan error, 1)
	go func() {
		runDone <- runOnce(ctx, cmd, cfg, jobSvc, newAdmissionGate(0, nil), 2, time.Minute)
	}()

	// Wait until job-drain-1 is actively executing in blockingProvider
	<-started

	// While worker 1 is actively executing job 1, enqueue jobs 2 and 3
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{ID: "job-drain-2", RequireReviewApproval: new(bool), Role: "implementer", Task: "task 2"}); err != nil {
		t.Fatalf("enqueue 2: %v", err)
	}
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{ID: "job-drain-3", RequireReviewApproval: new(bool), Role: "implementer", Task: "task 3"}); err != nil {
		t.Fatalf("enqueue 3: %v", err)
	}

	// Release provider execution
	close(release)

	if err := <-runDone; err != nil {
		t.Fatalf("runOnce failed: %v", err)
	}

	for _, id := range []string{"job-drain-1", "job-drain-2", "job-drain-3"} {
		j, err := jobSvc.Get(ctx, id)
		if err != nil {
			t.Fatalf("get job %s: %v", id, err)
		}
		if j.State != "done" {
			t.Errorf("job %s state = %q, want done", id, j.State)
		}
	}
}

func TestRunContinuouslyDrainsActiveJobBeforeShutdown(t *testing.T) {
	provider := &blockingProvider{started: make(chan struct{}, 1), release: make(chan struct{}), inner: mock.New()}
	cmd, cfg, jobSvc := newWorkerTestHarness(t, provider)
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	completed := make(chan struct{})
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(func() {
		cancel()
		releaseProvider()
		select {
		case <-completed:
		case <-time.After(5 * time.Second):
			t.Error("continuous worker did not stop during cleanup")
		}
	})

	for _, id := range []string{"job-shutdown-active", "job-shutdown-queued"} {
		if err := jobSvc.Enqueue(context.Background(), &project.DelegateJob{ID: id, RequireReviewApproval: new(bool), Role: "implementer", Task: id}); err != nil {
			t.Fatalf("enqueue %s: %v", id, err)
		}
	}

	go func() {
		defer close(completed)
		runDone <- runContinuously(ctx, context.Background(), cmd, cfg, jobSvc, newAdmissionGate(0, nil), 1, time.Minute, time.Minute)
	}()
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("continuous worker did not start the active job")
	}

	cancel()
	select {
	case err := <-runDone:
		t.Fatalf("runContinuously returned before active work was released: %v", err)
	default:
	}
	releaseProvider()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("runContinuously returned %v, want clean drain", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runContinuously did not return after active work completed")
	}

	active, err := jobSvc.Get(context.Background(), "job-shutdown-active")
	if err != nil || active.State != string(project.DelegateJobDone) {
		t.Fatalf("active job = %+v, %v; want done", active, err)
	}
	queued, err := jobSvc.Get(context.Background(), "job-shutdown-queued")
	if err != nil || queued.State != string(project.DelegateJobQueued) {
		t.Fatalf("queued job = %+v, %v; want queued after local shutdown", queued, err)
	}
}

// TestRunContinuouslySecondSignalForcesActiveJob proves the second shutdown
// signal cancels an active run before the grace expires and still returns a
// joined, typed outcome after the job's terminal persistence.
func TestRunContinuouslySecondSignalForcesActiveJob(t *testing.T) {
	provider := &blockingProvider{started: make(chan struct{}, 1), release: make(chan struct{}), inner: mock.New()}
	cmd, cfg, jobSvc := newWorkerTestHarness(t, provider)
	ctx, cancel := context.WithCancel(context.Background())
	forceCtx, force := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	completed := make(chan struct{})
	var releaseOnce sync.Once
	releaseProvider := func() { releaseOnce.Do(func() { close(provider.release) }) }
	t.Cleanup(func() {
		cancel()
		force()
		releaseProvider()
		select {
		case <-completed:
		case <-time.After(5 * time.Second):
			t.Error("continuous worker did not stop during cleanup")
		}
	})
	if err := jobSvc.Enqueue(context.Background(), &project.DelegateJob{ID: "job-forced-active", RequireReviewApproval: new(bool), Role: "implementer", Task: "forced"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	go func() {
		defer close(completed)
		runDone <- runContinuously(ctx, forceCtx, cmd, cfg, jobSvc, newAdmissionGate(0, nil), 1, time.Minute, time.Minute)
	}()
	select {
	case <-provider.started:
	case <-time.After(5 * time.Second):
		t.Fatal("continuous worker did not start the active job")
	}
	cancel() // first signal: drain
	force()  // second signal: cancel runs now
	select {
	case err := <-runDone:
		if !errors.Is(err, workerpool.ErrShutdownForced) {
			t.Fatalf("runContinuously error = %v, want ErrShutdownForced", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runContinuously did not return after the forced shutdown")
	}
	job, err := jobSvc.Get(context.Background(), "job-forced-active")
	if err != nil {
		t.Fatalf("get forced job: %v", err)
	}
	if job.State != string(project.DelegateJobFailed) {
		t.Fatalf("forced job state = %q, want failed under the existing cancellation policy", job.State)
	}
}

type staticBoard struct {
	tickets []worklog.BoardTicket
}

func (s staticBoard) Board(context.Context) (worklog.Board, error) {
	return worklog.Board{Tickets: s.tickets}, nil
}

func (s staticBoard) Record(_ context.Context, entry *project.WorkLogEntry) (*project.WorkLogEntry, error) {
	return entry, nil
}

type countingProvider struct {
	calls int
	inner run_flow.Provider
}

func (c *countingProvider) Name() string { return c.inner.Name() }

func (c *countingProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	c.calls++
	return c.inner.Complete(ctx, req)
}

func (c *countingProvider) CountChangedLines(orig, corr string) int {
	return c.inner.CountChangedLines(orig, corr)
}

func TestWorkerPreFlightSkipsCompletedTicketWithZeroTokens(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(work)
	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	{
		sink, _ := orchsqlite.Open(dbPath)
		for _, id := range []string{"implementer", "reviewer"} {
			_ = sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture"})
		}
		_ = sink.Close()
	}

	cp := &countingProvider{inner: mock.New()}
	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: work, Providers: []run_flow.Provider{cp}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}
	cfg.WorkspaceDir = work
	cfg.Board = staticBoard{
		tickets: []worklog.BoardTicket{
			{
				Entry: project.WorkLogEntry{
					ID:     "wl_done_1",
					Title:  "Already finished ticket",
					Role:   "implementer",
					Status: project.WorkStatusDone,
				},
			},
		},
	}

	jobSvc := delegate_jobs.NewService(cfg.Jobs)
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{
		ID:       "job-done-ticket",
		Role:     "implementer",
		Provider: "mock",
		Model:    "a-model",
		Task:     "do already finished work",
		TicketID: "wl_done_1",
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	claimed, err := jobSvc.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
		t.Fatalf("executeJob: %v", err)
	}
	if cp.calls != 0 {
		t.Fatalf("provider calls = %d, want 0 (zero tokens)", cp.calls)
	}

	got, err := jobSvc.Get(ctx, "job-done-ticket")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.State != string(project.DelegateJobSkipped) {
		t.Fatalf("job state = %q, want %q", got.State, project.DelegateJobSkipped)
	}
	if got.Error != "ticket already completed" {
		t.Fatalf("job error = %q, want %q", got.Error, "ticket already completed")
	}
}

// TestTheWorkerResolvesTheDeclaredWorkspaceOverItsWorkingDirectory covers the
// workspace of a detached worker. The working directory of a detached process
// is not a promise about where the work belongs: the worker spawned by the MCP
// server inherits the variable that names the workspace of the delegation, and
// that workspace wins.
func TestTheWorkerResolvesTheDeclaredWorkspaceOverItsWorkingDirectory(t *testing.T) {
	declared := t.TempDir()
	// The working directory is somewhere else entirely: the home directory of
	// the person that launched the server.
	elsewhere := t.TempDir()
	t.Chdir(elsewhere)
	t.Setenv(orchdelegation.WorkspaceEnvVar, declared)

	got, err := workerWorkspace()
	if err != nil {
		t.Fatalf("workerWorkspace: %v", err)
	}
	if got != declared {
		t.Fatalf("workspace = %q, want the declared %q", got, declared)
	}
}

// TestTheWorkerFallsBackToItsWorkingDirectory proves that a worker launched by
// hand, without the variable, still runs where it stands.
func TestTheWorkerFallsBackToItsWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv(orchdelegation.WorkspaceEnvVar, "")

	got, err := workerWorkspace()
	if err != nil {
		t.Fatalf("workerWorkspace: %v", err)
	}
	if got != dir {
		t.Fatalf("workspace = %q, want the working directory %q", got, dir)
	}
}

// TestTheWorkerRefusesADeclaredWorkspaceThatIsNotThere proves that a declared
// workspace that does not exist is an error and not a silent fallback to the
// working directory: a person that declares a workspace does not get another
// one in silence.
func TestTheWorkerRefusesADeclaredWorkspaceThatIsNotThere(t *testing.T) {
	t.Chdir(t.TempDir())
	missing := filepath.Join(t.TempDir(), "missing")
	t.Setenv(orchdelegation.WorkspaceEnvVar, missing)

	if _, err := workerWorkspace(); err == nil {
		t.Fatal("expected an error for a workspace that is not there")
	}
}
