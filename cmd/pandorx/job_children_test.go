package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestSealedChildResultsTreatsCancelledAsTerminal(t *testing.T) {
	db, err := platsqlite.Open(filepath.Join(t.TempDir(), "children.db"), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	cancelled := &project.DelegateJob{ID: "cancelled-child", GroupID: "batch-cancelled", Role: "implementer", Task: "child"}
	if err := repo.Enqueue(ctx, cancelled); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.RequestCancellation(ctx, cancelled.ID, ""); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	raw, err := sealedChildResults(repo, cmd, "batch-cancelled", 1)
	if err != nil {
		t.Fatalf("sealed cancelled child: %v", err)
	}
	var results []childResult
	if err := json.Unmarshal(raw, &results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].ID != cancelled.ID || results[0].State != string(project.DelegateJobCancelled) {
		t.Fatalf("child results = %+v", results)
	}
}

func TestJobChildrenApprovalReleasesParentSlotAndReusesBatch(t *testing.T) {
	globalHome(t)
	t.Chdir(t.TempDir())
	t.Setenv(run_flow.DelegatedRoleEnv, "")
	t.Setenv("PANDORX_NO_AUTOSTART", "1")
	t.Setenv("PANDORX_WORKER_CONCURRENCY", "1")
	path := filepath.Join(t.TempDir(), "project.db")
	t.Setenv("PANDORX_DB", path)
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "test fixture"); err != nil {
		t.Fatal(err)
	}
	delegateTestCatalog(t)
	db, err := platsqlite.Open(path, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	if _, err := pddsqlite.NewBoardStoreSQLite(db).UpsertTask(ctx, board.Task{
		Slug: "fixture", Title: "Approved fixture", PlanMarkdown: "# Approved fixture", Status: board.TaskStatusProgress,
	}); err != nil {
		t.Fatal(err)
	}
	parent := &project.DelegateJob{ID: "parent", Role: "orchestrator", Provider: "mock", Model: "a-model", Task: "coordinate fixture", State: "queued"}
	if err := repo.Enqueue(ctx, parent); err != nil {
		t.Fatal(err)
	}
	claimedParent, err := repo.Claim(ctx, "single-slot", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	question := project.ChildDelegationPrefix + `{"mode":"pandorx","units":[{"role":"implementer","ticket":"fixture"}]}`
	if err := repo.PauseNeedsInput(ctx, leaseOf(claimedParent), question, "lineage-parent", "step-parent"); err != nil {
		t.Fatal(err)
	}
	parent, err = repo.Get(ctx, "parent")
	if err != nil {
		t.Fatal(err)
	}
	if parent.State != string(project.DelegateJobNeedsInput) || parent.ClaimedBy != "" {
		t.Fatalf("parent should be paused without holding a worker slot: %+v", parent)
	}
	_, batch, err := parent.ChildProposal()
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		return executeCapability(t, append([]string{"job", "children", parent.ID}, args...)...)
	}
	if _, err := run("--resume", batch); err == nil {
		t.Fatal("parent resumed without approval")
	}
	if _, err := run("--approve", "stale"); err == nil {
		t.Fatal("accepted a different proposal")
	}
	for range 2 {
		if out, err := run("--approve", batch); err != nil {
			t.Fatalf("approve batch: %v\n%s", err, out)
		}
	}
	if _, err := run("--reject", batch); err == nil {
		t.Fatal("replaced an existing approval with rejection")
	}
	children, err := repo.ListGroup(ctx, batch)
	if err != nil || len(children) != 1 {
		t.Fatalf("batch contains %d children: %v", len(children), err)
	}
	if _, err := run("--resume", batch); err == nil {
		t.Fatal("parent resumed while child was pending")
	}
	child, err := repo.Claim(ctx, "single-slot", time.Minute)
	if err != nil || child.ID != children[0].ID {
		t.Fatalf("expected child to claim freed parent slot: %+v, %v", child, err)
	}
	if err := repo.Complete(ctx, leaseOf(child), "lineage-child", "step-child", "verified", time.Now()); err != nil {
		t.Fatal(err)
	}
	if out, err := run("--resume", batch); err != nil {
		t.Fatalf("resume parent: %v\n%s", err, out)
	}
	parent, err = repo.Get(ctx, "parent")
	if err != nil || parent.State != "queued" || !strings.Contains(parent.UserAnswer, "lineage-child") {
		t.Fatalf("expected linked child results on the resumed parent: %+v, %v", parent, err)
	}
}
