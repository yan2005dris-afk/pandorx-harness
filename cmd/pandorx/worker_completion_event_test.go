package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/junie"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mock"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// jobCompletionEvent returns the terminal job event of a job id, if recorded.
func jobCompletionEvent(events []run_flow.Event, jobID string) *run_flow.Event {
	for i := range events {
		if events[i].JobID == jobID && events[i].Step == "job" && events[i].Phase == run_flow.EventPhaseEnd {
			return &events[i]
		}
	}
	return nil
}

func TestWorkerEmitsJobCompletionEventOnSuccess(t *testing.T) {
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
	rec := &recordingEvents{}
	cfg.Events = rec

	jobSvc := delegate_jobs.NewService(cfg.Jobs)
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{ID: "job-event-done", RequireReviewApproval: new(bool), Role: "implementer", Task: "emit completion", Provider: "mock", Model: "a-model"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %+v", err, claimed)
	}
	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err != nil {
		t.Fatalf("execute: %v", err)
	}
	done, _ := jobSvc.Get(ctx, claimed.ID)

	event := jobCompletionEvent(rec.events, claimed.ID)
	if event == nil {
		t.Fatalf("no terminal job event among %+v", rec.events)
	}
	if event.State != string(project.DelegateJobDone) {
		t.Fatalf("completion state = %q, want done", event.State)
	}
	if event.LineageID != done.LineageID || event.LineageID == "" {
		t.Fatalf("completion lineage = %q, want %q", event.LineageID, done.LineageID)
	}
	if event.Warning != "" {
		t.Fatalf("successful completion carries warning %q", event.Warning)
	}
}

func TestWorkerEmitsJobCompletionEventOnFailure(t *testing.T) {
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
	cfg.Authorization = denyAuth{}
	rec := &recordingEvents{}
	cfg.Events = rec

	jobSvc := delegate_jobs.NewService(cfg.Jobs)
	if err := jobSvc.Enqueue(ctx, &project.DelegateJob{ID: "job-event-failed", Role: "implementer", Task: "fail", Provider: "mock", Model: "a-model"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(ctx, "w", time.Minute)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %+v", err, claimed)
	}
	if err := executeJob(ctx, cmd, cfg, jobSvc, claimed, time.Minute); err == nil {
		t.Fatal("expected unauthorized failure")
	}

	event := jobCompletionEvent(rec.events, claimed.ID)
	if event == nil {
		t.Fatalf("no terminal job event among %+v", rec.events)
	}
	if event.State != string(project.DelegateJobFailed) {
		t.Fatalf("completion state = %q, want failed", event.State)
	}
	if event.Warning == "" {
		t.Fatal("failed completion must carry the cause as warning")
	}
}

func TestWorkerReportsJunieAuthFailureFromItsWorktree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Junie fixture uses a shell")
	}
	ctx := context.Background()
	repo := initGitRepo(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PANDORX_TEST_ROOT", repo)
	bin := filepath.Join(t.TempDir(), "junie")
	if err := os.WriteFile(bin, []byte(`#!/bin/sh
		if [ "$PWD" = "$PANDORX_TEST_ROOT" ] || [ ! -f "$PWD/.git" ]; then
			echo "expected an isolated git worktree" >&2
			exit 2
		fi
		printf '%s\n' 'Cannot find authorization. Please authenticate before running Junie.' 'credential-marker'
	`), 0o700); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(repo, ".pandorx", "pandorx.db")
	sink, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	for role, provider := range map[string]string{"implementer": "junie", "reviewer": "mock"} {
		if err := sink.RegisterAgentProfile(ctx, governance.AgentProfile{ID: role, Version: "1.0.0", Provider: provider, Model: "a-model", Description: "test fixture"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := sink.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := &cobra.Command{}
	cmd.SetErr(&mockWriter{})
	cfg, _, closeFn, err := orchcli.BuildDelegationConfig(cmd, orchcli.DelegationOptions{
		DBPath: dbPath, WorkspaceDir: repo, Providers: []run_flow.Provider{junie.NewWithBinary(bin), mock.New()}, WarnPrefix: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer closeFn()
	cfg.Authorization = allowAuth{}
	rec := &recordingEvents{}
	cfg.Events = rec
	cfg.JobLogDir = t.TempDir()

	svc := delegate_jobs.NewService(cfg.Jobs)
	job := &project.DelegateJob{ID: "job-junie-auth", RequireReviewApproval: new(bool), Role: "implementer", Task: "OK", Provider: "junie", Model: "a-model"}
	if err := svc.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := svc.Claim(ctx, "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := executeJob(ctx, cmd, cfg, svc, claimed, time.Minute); err == nil {
		t.Fatal("expected the worker to report failed authentication")
	}
	failed, err := svc.Get(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.State != "failed" || failed.ResultCode != run_flow.ProviderAuthFailed || failed.LineageID == "" {
		t.Fatalf("unexpected persisted result: %+v", failed)
	}
	event := jobCompletionEvent(rec.events, job.ID)
	if event == nil || event.State != failed.State || event.ResultCode != failed.ResultCode || event.LineageID != failed.LineageID {
		t.Fatalf("completion %v does not match persisted result", event)
	}
	for _, event := range rec.events {
		if event.State == "reviewing" {
			t.Fatal("review ran after the implementer failed authentication")
		}
	}
	log, err := delegate_jobs.TailLogInDir(cfg.JobLogDir, job.ID, 30)
	if err != nil || !strings.Contains(log, "result_code=provider_auth_failed") || strings.Contains(log, "credential-marker") {
		t.Fatalf("unexpected job log: %s, %v", log, err)
	}
}
