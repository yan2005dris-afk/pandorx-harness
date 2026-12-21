package cli

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/spf13/cobra"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/delegation"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/provider/mock"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// queueTTLWorkerFixture builds a real workspace, DB, delegation config and a
// counting mock provider, so a test can drive claim and execution end to end.
func queueTTLWorkerFixture(t *testing.T) (cfg delegation.DelegationConfig, cmd *cobra.Command, jobsSvc *jobs.Service, provider *countingProvider, db *sqlite.DB) {
	t.Helper()
	ctx := t.Context()
	work := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Chdir(work)
	dbPath := filepath.Join(work, ".pandorx", "pandorx.db")
	sink, err := runner.Open(dbPath)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	for _, id := range []string{"implementer", "reviewer"} {
		if err := sink.RegisterAgentProfile(ctx, capabilities.AgentProfile{
			ID: id, Version: "1.0.0", Provider: "mock", Model: "a-model", Description: "test fixture",
		}); err != nil {
			t.Fatalf("register %s: %v", id, err)
		}
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("close workspace: %v", err)
	}

	provider = &countingProvider{inner: mock.New()}
	cmd = &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := BuildDelegationConfig(cmd, DelegationOptions{
		DBPath: dbPath, WorkspaceDir: work, Providers: []runner.Provider{provider}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatalf("build delegation config: %v", err)
	}
	t.Cleanup(closeFn)
	cfg.Authorization = allowAuth{}

	db, err = sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open aging handle: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	jobsSvc = jobs.NewService(cfg.Jobs).WithQueueTTL(time.Minute)
	return cfg, cmd, jobsSvc, provider, db
}

// ageQueuedRow pushes a queued Job past any short TTL without sleeping.
func ageQueuedRow(t *testing.T, db *sqlite.DB, id string) {
	t.Helper()
	if _, err := db.DB.ExecContext(t.Context(), `UPDATE delegation_jobs SET queued_at = ? WHERE id = ?`,
		time.Now().UTC().Add(-time.Hour), id); err != nil {
		t.Fatalf("age queued job %s: %v", id, err)
	}
}

// TestWorkerRunsAnsweredJobAfterQueueTTL is A32.3/R3 end to end: an applied
// human answer past the TTL is claimed and executed, never expired.
func TestWorkerRunsAnsweredJobAfterQueueTTL(t *testing.T) {
	ctx := t.Context()
	cfg, cmd, jobsSvc, provider, db := queueTTLWorkerFixture(t)
	const id = "job-worker-answered-ttl"
	if err := jobsSvc.Enqueue(ctx, &jobs.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "a-model", Task: "continue the work", RequireReviewApproval: new(bool),
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobsSvc.Claim(ctx, "setup", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("setup claim: %+v, %v", claimed, err)
	}
	if err := jobsSvc.PauseNeedsInput(ctx, leaseOf(claimed), "Which storage?", "lin-1", "step-1"); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if err := jobs.AnswerCheckpoint(ctx, cfg.Jobs, jobs.AnswerInput{
		JobID: id, Answer: "SQLite", Surface: jobs.AnswerSurfaceCLI,
	}, "tester"); err != nil {
		t.Fatalf("answer: %v", err)
	}
	ageQueuedRow(t, db, id)

	resumed, err := jobsSvc.Claim(ctx, "worker", time.Minute)
	if err != nil || resumed == nil || resumed.ID != id {
		t.Fatalf("claim answered job = %+v, %v; want %s", resumed, err, id)
	}
	if !resumed.ResumedFromAnswer {
		t.Fatal("worker claim did not see the pending answer")
	}
	if err := executeJob(ctx, cmd, cfg, jobsSvc, resumed, time.Minute); err != nil {
		t.Fatalf("execute answered job: %v", err)
	}
	done, err := jobsSvc.Get(ctx, id)
	if err != nil {
		t.Fatalf("get executed job: %v", err)
	}
	if done.State != string(jobs.DelegateJobDone) {
		t.Fatalf("answered job = state %q, want done (never expired)", done.State)
	}
	if provider.calls == 0 {
		t.Fatal("provider was never invoked for the answered job")
	}
}

// TestWorkerExpiresUnansweredJobAfterQueueTTL keeps the other half of the
// contract: a Job nobody answered is still expired and never executed.
func TestWorkerExpiresUnansweredJobAfterQueueTTL(t *testing.T) {
	ctx := t.Context()
	_, _, jobsSvc, provider, db := queueTTLWorkerFixture(t)
	const id = "job-worker-unanswered-ttl"
	if err := jobsSvc.Enqueue(ctx, &jobs.DelegateJob{
		ID: id, Role: "implementer", Provider: "mock", Model: "a-model", Task: "nobody answered", RequireReviewApproval: new(bool),
	}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	ageQueuedRow(t, db, id)

	got, err := jobsSvc.Claim(ctx, "worker", time.Minute)
	if got != nil || !errors.Is(err, jobs.ErrNoQueuedJob) {
		t.Fatalf("claim unanswered stale job = %+v, %v; want ErrNoQueuedJob", got, err)
	}
	stored, err := jobsSvc.Get(ctx, id)
	if err != nil {
		t.Fatalf("get stale job: %v", err)
	}
	if stored.State != string(jobs.DelegateJobExpired) || stored.Error != "job expired in queue" {
		t.Fatalf("stale job = state %q reason %q, want expired in queue", stored.State, stored.Error)
	}
	if provider.calls != 0 {
		t.Fatalf("provider calls = %d, want none for an expired Job", provider.calls)
	}
}
