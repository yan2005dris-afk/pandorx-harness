package main

import (
	"context"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobCancelCommandReportsIdempotentStates(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_DB", workerDBPath(workspace))
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	for _, id := range []string{"running", "paused"} {
		jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: id}))
	}
	_, err = repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	paused, err := repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	lease := delegate_jobs.Lease{JobID: paused.ID, WorkerID: paused.ClaimedBy, Generation: paused.LeaseGeneration, AttemptID: paused.AttemptID}
	jobCancelTestNoError(t, repo.PauseNeedsInput(ctx, lease, "question", "lineage", "step"))
	jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: "queued", Role: "implementer", Task: "queued"}))
	run := func(id string) (string, error) {
		return executeCapability(t, "job", "cancel", id, "--workspace", workspace)
	}
	for _, tc := range []struct{ id, want string }{
		{"queued", "state=cancelled result=cancelled_before_execution"},
		{"queued", "state=cancelled result=already_cancelled"},
		{"running", "state=cancelling result=request_accepted process=termination_pending"},
		{"running", "state=cancelling result=already_requested process=termination_pending"},
	} {
		out, err := run(tc.id)
		if err != nil || !strings.Contains(out, tc.want) {
			t.Fatalf("cancel %s = %q, %v", tc.id, out, err)
		}
	}
	for id, want := range map[string]string{"missing": "job not found", "paused": "not cancellable"} {
		if _, err := run(id); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s job error = %v", id, err)
		}
	}
}

func jobCancelTestNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestJobCancelForceIndeterminate(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_DB", workerDBPath(workspace))
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	for _, id := range []string{"stuck", "running"} {
		jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: id}))
	}
	stuck, err := repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	_, err = repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	_, err = repo.RequestCancellation(ctx, stuck.ID, "")
	jobCancelTestNoError(t, err)
	run := func(args ...string) (string, error) {
		return executeCapability(t, append([]string{"job", "cancel"}, append(args, "--workspace", workspace)...)...)
	}

	// A fresh request for a running job is graceful even with the force flag.
	out, err := run("running", "--force-indeterminate")
	if err != nil || !strings.Contains(out, "state=cancelling") || !strings.Contains(out, "request_accepted") {
		t.Fatalf("running forced cancel = %q, %v", out, err)
	}
	// Without force a stuck job stays pending and points at the manual escape.
	out, err = run(stuck.ID)
	if err != nil || !strings.Contains(out, "already_requested") || !strings.Contains(out, "--force-indeterminate") {
		t.Fatalf("pending cancel = %q, %v", out, err)
	}
	// Force closes the unconfirmed stop as indeterminate, not cancelled, once.
	for _, want := range []string{"state=failed result=cancellation_indeterminate", "already_cancellation_indeterminate"} {
		out, err = run(stuck.ID, "--force-indeterminate")
		if err != nil || !strings.Contains(out, want) {
			t.Fatalf("forced cancel = %q, want %q, %v", out, want, err)
		}
	}
}

func TestJobCancelReasonIsSanitizedAndStored(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_DB", workerDBPath(workspace))
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: "reason", Role: "implementer", Task: "task"}))
	out, err := executeCapability(t, "job", "cancel", "reason", "--reason", "  deploy\x00 freeze token=abc123  ", "--workspace", workspace)
	if err != nil {
		t.Fatalf("cancel with reason: %v (%s)", err, out)
	}
	stored, err := repo.Get(ctx, "reason")
	want := "human_requested: deploy freeze token=[REDACTED]"
	if err != nil || stored.CancelReason != want {
		t.Fatalf("stored reason = %+v, %v; want %q", stored, err, want)
	}
	if !strings.Contains(out, `reason="`+want+`"`) {
		t.Fatalf("cancel output does not report the reason: %s", out)
	}
}
