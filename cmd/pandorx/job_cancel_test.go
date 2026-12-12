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
