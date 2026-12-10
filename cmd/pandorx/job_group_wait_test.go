package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobWaitGroupWakesOnStateEventAndReturnsCursorAndMetrics(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Chdir(workspace)
	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	authorizeReviews := true
	job := &project.DelegateJob{
		ID: "job-group-wait", GroupID: "group-wait", AuthorizePRReview: &authorizeReviews,
		Role: "implementer", Provider: "mock", Model: "m", Task: "fix issue 468", TicketID: "issue-468",
	}
	if err := repo.Enqueue(context.Background(), job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	initial, err := repo.ListGroupEvents(context.Background(), "group-wait", 0, 10)
	if err != nil || len(initial) != 1 {
		t.Fatalf("initial events = %+v, %v", initial, err)
	}
	claimed, err := repo.Claim(context.Background(), "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	cmd := newJobWaitCmd()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--group", "group-wait", "--cursor", "1", "--json", "--timeout", "3s"})
	done := make(chan error, 1)
	go func() { done <- cmd.Execute() }()

	time.Sleep(50 * time.Millisecond)
	if err := repo.Complete(context.Background(), leaseOf(claimed), "lineage-468", "step-1", "finished", time.Now().UTC()); err != nil {
		t.Fatalf("complete: %v", err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("wait command: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("group wait did not wake from the database event")
	}

	var result groupWaitOutput
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatalf("decode group wait JSON %q: %v", output.String(), err)
	}
	if result.GroupID != "group-wait" || !result.Complete || result.Cursor <= initial[0].Cursor {
		t.Fatalf("group wait result = %+v", result)
	}
	if len(result.Events) != 2 || result.Events[len(result.Events)-1].State != string(project.DelegateJobDone) || result.Events[len(result.Events)-1].LineageID != "lineage-468" {
		t.Fatalf("group wait events = %+v", result.Events)
	}
	if len(result.Jobs) != 1 || result.Jobs[0].ID != job.ID || result.Jobs[0].Output != "finished" {
		t.Fatalf("group wait job results = %+v", result.Jobs)
	}
	if result.Metrics.WaitNotifications == 0 || result.Metrics.CoordinatorProviderCalls != 0 || result.Metrics.CoordinatorTokensIn != 0 || result.Metrics.CoordinatorTokensOut != 0 || result.Metrics.ImplementationReviewUsageAvailable {
		t.Fatalf("group wait metrics = %+v", result.Metrics)
	}
}
