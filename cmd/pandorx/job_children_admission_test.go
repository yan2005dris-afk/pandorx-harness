package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// admissionFixture is a paused orchestrator with a valid proposal, a
// temporary workspace database and a temporary machine home.
type admissionFixture struct {
	home, workspace string
	db              *platsqlite.DB
	repo            *projectsqlite.DelegateJobRepositorySQLite
	parent          *project.DelegateJob
	batch           string
}

func newAdmissionFixture(t *testing.T, units int) *admissionFixture {
	t.Helper()
	return newAdmissionFixtureMode(t, units, "pandorx")
}

func newAdmissionFixtureMode(t *testing.T, units int, mode string) *admissionFixture {
	t.Helper()
	home, workspace := globalHome(t), t.TempDir()
	t.Chdir(workspace)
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
	t.Cleanup(func() { _ = db.Close() })
	ctx := t.Context()
	proposal := project.ChildDelegationProposal{Mode: mode}
	boardStore := pddsqlite.NewBoardStoreSQLite(db)
	for index := range units {
		ticket := fmt.Sprintf("fixture-%d", index+1)
		if _, err := boardStore.UpsertTask(ctx, board.Task{Slug: ticket, Title: ticket, PlanMarkdown: "# " + ticket, Status: board.TaskStatusProgress}); err != nil {
			t.Fatal(err)
		}
		proposal.Units = append(proposal.Units, project.ChildDelegationUnit{Role: "implementer", Ticket: ticket})
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: "parent", Role: "orchestrator", Provider: "mock", Model: "a-model", Task: "coordinate", State: "queued"}); err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.Claim(ctx, "single-slot", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), project.ChildDelegationPrefix+string(raw), "lineage-parent", "step-parent"); err != nil {
		t.Fatal(err)
	}
	parent, err := repo.Get(ctx, "parent")
	if err != nil {
		t.Fatal(err)
	}
	_, batch, err := parent.ChildProposal()
	if err != nil {
		t.Fatal(err)
	}
	return &admissionFixture{home: home, workspace: workspace, db: db, repo: repo, parent: parent, batch: batch}
}

// configure writes the delegation section of the machine or workspace layer.
func (f *admissionFixture) configure(t *testing.T, layer, delegation string) {
	t.Helper()
	dir := f.workspace
	if layer == "machine" {
		dir = f.home
	}
	path := filepath.Join(dir, ".pandorx", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"delegation":`+delegation+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f *admissionFixture) approve(t *testing.T, extra ...string) (string, error) {
	t.Helper()
	return executeCapability(t, append([]string{"job", "children", f.parent.ID, "--approve", f.batch}, extra...)...)
}

// assertNoMutation proves a rejected batch left no row and the parent is
// still the same paused checkpoint.
func (f *admissionFixture) assertNoMutation(t *testing.T) {
	t.Helper()
	var decisions, groups, jobs, events int
	if err := f.db.DB.QueryRowContext(t.Context(), `SELECT
		(SELECT COUNT(*) FROM delegation_child_decisions WHERE batch_id = ?),
		(SELECT COUNT(*) FROM delegation_job_groups WHERE id = ?),
		(SELECT COUNT(*) FROM delegation_jobs WHERE group_id = ?),
		(SELECT COUNT(*) FROM delegation_group_events WHERE group_id = ?)`,
		f.batch, f.batch, f.batch, f.batch).Scan(&decisions, &groups, &jobs, &events); err != nil {
		t.Fatal(err)
	}
	if decisions+groups+jobs+events != 0 {
		t.Fatalf("rejected batch left rows: decisions=%d groups=%d jobs=%d events=%d", decisions, groups, jobs, events)
	}
	parent, err := f.repo.Get(t.Context(), f.parent.ID)
	if err != nil || parent.State != string(project.DelegateJobNeedsInput) || parent.Question != f.parent.Question {
		t.Fatalf("rejected batch changed the parent: %+v, %v", parent, err)
	}
}

func TestJobChildrenOversizedBatchLeavesNoMutation(t *testing.T) {
	f := newAdmissionFixture(t, 2)
	f.configure(t, "workspace", `{"max_children_per_job":1}`)
	if out, err := f.approve(t); err == nil || !strings.Contains(err.Error(), "max_children_per_job") {
		t.Fatalf("approve over the children limit = %v\n%s", err, out)
	}
	f.assertNoMutation(t)
	f.configure(t, "workspace", `{"max_children_per_job":2}`)
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve within the limit: %v\n%s", err, out)
	}
	if jobs, err := f.repo.ListGroup(t.Context(), f.batch); err != nil || len(jobs) != 2 {
		t.Fatalf("dispatched %d children: %v", len(jobs), err)
	}
}

func TestJobChildrenAppliesTreeLimits(t *testing.T) {
	f := newAdmissionFixture(t, 1)
	ctx := t.Context()
	if err := f.repo.Enqueue(ctx, &project.DelegateJob{ID: "ancestor", Role: "orchestrator", Task: "root"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.DB.ExecContext(ctx, "UPDATE delegation_jobs SET group_id = ? WHERE id = ?", "ancestor-batch", f.parent.ID); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][2]string{{"ancestor-batch", "ancestor"}, {"old-batch", f.parent.ID}} {
		if _, err := f.db.DB.ExecContext(ctx, `INSERT INTO delegation_child_decisions(batch_id,parent_job_id,parent_step_id,decision,mode,decided_at)
			VALUES (?,?,?,'approve','pandorx',?)`, row[0], row[1], "step-"+row[0], time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"old-1", "old-2"} {
		if err := f.repo.Enqueue(ctx, &project.DelegateJob{ID: id, GroupID: "old-batch", Role: "implementer", Task: "old child"}); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := f.approve(t); err == nil || !strings.Contains(err.Error(), "max_depth") {
		t.Fatalf("approve from depth 1 under max_depth 1 = %v\n%s", err, out)
	}
	f.assertNoMutation(t)
	f.configure(t, "workspace", `{"max_depth":2,"max_descendants_total":2}`)
	if out, err := f.approve(t); err == nil || !strings.Contains(err.Error(), "max_descendants_total") {
		t.Fatalf("approve with two existing descendants and one unit = %v\n%s", err, out)
	}
	f.assertNoMutation(t)
	f.configure(t, "workspace", `{"max_depth":2,"max_descendants_total":3}`)
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve after raising the limits: %v\n%s", err, out)
	}
}

func TestJobChildrenRejectsCyclicTree(t *testing.T) {
	f := newAdmissionFixture(t, 1)
	ctx := t.Context()
	if _, err := f.db.DB.ExecContext(ctx, "UPDATE delegation_jobs SET group_id = ? WHERE id = ?", "cycle-batch", f.parent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.DB.ExecContext(ctx, `INSERT INTO delegation_child_decisions(batch_id,parent_job_id,parent_step_id,decision,mode,decided_at)
		VALUES ('cycle-batch',?,'step-cycle','approve','pandorx',?)`, f.parent.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if out, err := f.approve(t); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("approve from a cyclic tree = %v\n%s", err, out)
	}
	f.assertNoMutation(t)
}

func TestJobChildrenResolvesMachineAndWorkspaceLimits(t *testing.T) {
	f := newAdmissionFixture(t, 2)
	f.configure(t, "machine", `{"max_children_per_job":1}`)
	if out, err := f.approve(t); err == nil || !strings.Contains(err.Error(), "max_children_per_job") {
		t.Fatalf("approve under the machine limit = %v\n%s", err, out)
	}
	// An explicit zero is "not configured": it never resets the machine cap.
	f.configure(t, "workspace", `{"max_children_per_job":0}`)
	if out, err := f.approve(t); err == nil || !strings.Contains(err.Error(), "max_children_per_job") {
		t.Fatalf("a zero workspace layer reset the machine limit = %v\n%s", err, out)
	}
	f.configure(t, "workspace", `{"max_children_per_job":2}`)
	if out, err := f.approve(t); err != nil {
		t.Fatalf("the workspace limit must override the machine one: %v\n%s", err, out)
	}
}

func TestJobChildrenDispatchInheritsRestrictively(t *testing.T) {
	f := newAdmissionFixture(t, 1)
	ctx := t.Context()
	if _, err := f.db.DB.ExecContext(ctx, `UPDATE delegation_jobs
		SET group_id = ?, skills = ?, priority = ?, max_attempts = ?, require_review_approval = ?, budget_lines = ?
		WHERE id = ?`, "parent-group", `["go-testing"]`, 3, 2, true, 40, f.parent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.DB.ExecContext(ctx, `INSERT INTO delegation_job_groups(id, authorize_pr_review, created_at) VALUES (?, 1, ?)`, "parent-group", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if out, err := f.approve(t); err != nil {
		t.Fatalf("approve: %v\n%s", err, out)
	}
	jobs, err := f.repo.ListGroup(ctx, f.batch)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("dispatched %d children: %v", len(jobs), err)
	}
	child := jobs[0]
	if !slices.Equal(child.Skills, []string{"go-testing"}) {
		t.Errorf("child skills = %v, want the parent's", child.Skills)
	}
	if child.Priority != 3 || child.MaxAttempts != 2 {
		t.Errorf("child priority/attempts = %d/%d, want the parent's 3/2", child.Priority, child.MaxAttempts)
	}
	if !child.ReviewApprovalRequired() {
		t.Error("child downgraded the parent review approval")
	}
	if child.BudgetLines != 40 {
		t.Errorf("child budget = %d, want the inherited 40 (the ticket has no cap)", child.BudgetLines)
	}
	group, err := f.repo.Group(ctx, f.batch)
	if err != nil || group.AuthorizePRReview {
		t.Errorf("child batch group authorization = %+v, %v; want false even when the parent group is authorized", group, err)
	}
}

func TestJobChildrenNeverInheritsPRReviewAuthorization(t *testing.T) {
	f := newAdmissionFixture(t, 1)
	if _, err := f.db.DB.ExecContext(t.Context(), `INSERT INTO delegation_job_groups(id, authorize_pr_review, created_at) VALUES (?, 1, ?)`, f.batch, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if out, err := f.approve(t); err == nil || !strings.Contains(err.Error(), "PR review authorization") {
		t.Fatalf("approve into an authorized group = %v\n%s", err, out)
	}
}

func TestJobChildrenQueuePreflightRejectsWholeBatch(t *testing.T) {
	f := newAdmissionFixture(t, 2)
	if err := f.repo.Enqueue(t.Context(), &project.DelegateJob{ID: "queued-1", Role: "implementer", Task: "queued"}); err != nil {
		t.Fatal(err)
	}
	if out, err := f.approve(t, "--max-queued", "1"); err == nil || !strings.Contains(err.Error(), "max-queued") {
		t.Fatalf("approve with one free slot for two units = %v\n%s", err, out)
	}
	f.assertNoMutation(t)
	if out, err := f.approve(t, "--max-queued", "3"); err != nil {
		t.Fatalf("approve with three slots: %v\n%s", err, out)
	}
}
