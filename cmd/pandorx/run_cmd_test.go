package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

type runTestWorkspace struct {
	root      string
	runs      *projectsqlite.ExecutionRunRepositorySQLite
	jobs      *projectsqlite.DelegateJobRepositorySQLite
	approvals *pddsqlite.ApprovalStoreSQLite
	mirror    *pddsqlite.BoardStoreSQLite
}

func newRunTestWorkspace(t *testing.T) *runTestWorkspace {
	t.Helper()
	t.Setenv("PANDORX_HOME", t.TempDir())
	root := t.TempDir()
	writePDDTestFile(t, root, "pdd/progress/demo.md", "# Plan: Demo\n\nStatus: progress\nRevision: 3\n\n## 1. Scope\n\n- S1: demo.\n")
	initPDDTestRepo(t, root)
	path, err := storage.ProjectDBPath(root)
	if err != nil {
		t.Fatal(err)
	}
	db, err := platformsqlite.Open(path, platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &runTestWorkspace{
		root: root, runs: projectsqlite.NewExecutionRunRepositorySQLite(db.DB),
		jobs:      projectsqlite.NewDelegateJobRepositorySQLite(db.DB),
		approvals: pddsqlite.NewApprovalStoreSQLite(db), mirror: pddsqlite.NewBoardStoreSQLite(db),
	}
}

func (w *runTestWorkspace) createRun(t *testing.T, key, slug string, revision int64, approvalID string) project.ExecutionRun {
	t.Helper()
	auth := project.Authorization{Basis: project.AuthorizationBasisLegacyTaskStatus, Scope: "project", Source: "policy", Reason: "test window"}
	if approvalID != "" {
		auth.Basis, auth.ApprovalID, auth.Reason = project.AuthorizationBasisApproval, approvalID, "allowed"
	}
	run := project.ExecutionRun{
		Task: project.FrozenTask{Slug: slug, Representation: project.TaskRepresentationMarkdown,
			Revision: revision, Status: "progress", PlanHash: "sha256:plan"},
		Authorization: auth, IdempotencyKey: key,
	}
	stored, _, err := w.runs.Create(context.Background(), &run)
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	return stored
}

func TestRunShowAndListDoNotMigrate(t *testing.T) {
	env := newRunTestWorkspace(t)
	ctx := context.Background()
	if _, err := env.mirror.UpsertTask(ctx, board.Task{Slug: "demo", Title: "Demo", Status: board.TaskStatusProgress}); err != nil {
		t.Fatal(err)
	}
	run := env.createRun(t, "key-visible", "demo", 3, "ap_visible")

	// A workspace without a database stays without one: a read never migrates.
	empty := t.TempDir()
	if out, err := executePDDTestCommand(t, empty, "run", "list"); err != nil || !strings.Contains(out, "No execution runs recorded.") {
		t.Fatalf("run list on an empty workspace = %q, %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(empty, ".pandorx", "pandorx.db")); !os.IsNotExist(err) {
		t.Fatalf("run list created a database: %v", err)
	}

	out, err := executePDDTestCommand(t, env.root, "run", "show", run.ID)
	if err != nil {
		t.Fatalf("run show: %v (%s)", err, out)
	}
	for _, want := range []string{run.ID, "state: authorized", "task: demo [markdown] revision 3", "authorization: approval approval=ap_visible"} {
		if !strings.Contains(out, want) {
			t.Errorf("run show does not contain %q:\n%s", want, out)
		}
	}
	jsonOut, err := executePDDTestCommand(t, env.root, "run", "show", run.ID, "--json")
	if err != nil || !strings.Contains(jsonOut, `"id": "`+run.ID+`"`) || !strings.Contains(jsonOut, `"plan_hash": "sha256:plan"`) {
		t.Fatalf("run show --json = %q, %v", jsonOut, err)
	}

	if out, err := executePDDTestCommand(t, env.root, "run", "list", "--task", "demo"); err != nil || !strings.Contains(out, run.ID) || !strings.Contains(out, "task=demo revision=3") {
		t.Fatalf("run list = %q, %v", out, err)
	}
	if out, err := executePDDTestCommand(t, env.root, "task", "show", "demo"); err != nil || !strings.Contains(out, "run: "+run.ID) {
		t.Fatalf("task show does not print the latest run: %q, %v", out, err)
	}
}

func TestPddDoctorReportsRunFindings(t *testing.T) {
	env := newRunTestWorkspace(t)
	ctx := context.Background()
	task, err := env.mirror.UpsertTask(ctx, board.Task{Slug: "demo", Title: "Demo", Status: board.TaskStatusProgress})
	if err != nil {
		t.Fatal(err)
	}

	// An applied approval that authorized no run.
	approval, claimed, err := env.approvals.Claim(ctx, pdddomain.ApprovalRequest{
		Proposal: pdddomain.ProposalRef{LineageID: "lin-orphan", Kind: pdddomain.ProposalKindPlan, Revision: 1},
		TaskSlug: "demo", Decision: pdddomain.DecisionApprove,
	})
	if err != nil || !claimed {
		t.Fatalf("claim approval = %+v, %v; want the first writer", approval, err)
	}
	if _, err := env.approvals.MarkApplied(ctx, approval.ID, task.Revision); err != nil {
		t.Fatal(err)
	}

	// A dispatched run that never bound a Job.
	unbound := env.createRun(t, "key-unbound", "demo", task.Revision, "")
	if _, err := env.runs.Transition(ctx, unbound.ID, project.RunStateAuthorized, 0, project.RunStateDispatched, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	// A run frozen at a revision the task never had.
	drifted := env.createRun(t, "key-drifted", "demo", task.Revision+1, "ap_drift")

	// A closed run whose Job is still queued.
	terminal := env.createRun(t, "key-terminal", "demo", task.Revision, "ap_terminal")
	job := &project.DelegateJob{
		ID: "job-live", Role: "implementer", Provider: "mock", Model: "m",
		Task: "do it", TicketID: "demo", IdempotencyKey: "run:" + terminal.ID,
	}
	if err := env.jobs.Enqueue(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := env.runs.AttachJob(ctx, terminal.ID, job.ID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := env.runs.Transition(ctx, terminal.ID, project.RunStateDispatched, 1, project.RunStateSucceeded, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	out, err := executePDDTestCommand(t, env.root, "pdd", "doctor")
	if err == nil {
		t.Fatalf("doctor should report R7 findings:\n%s", out)
	}
	for _, want := range []string{"[R7]", approval.ID, "no run consumed it", unbound.ID, "without a job",
		drifted.ID, "froze revision", terminal.ID, job.ID, "still queued"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output does not contain %q:\n%s", want, out)
		}
	}
}
