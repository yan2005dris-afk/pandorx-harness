package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func openJobTreeTestRepo(t *testing.T) (*platsqlite.DB, *projectsqlite.DelegateJobRepositorySQLite) {
	t.Helper()
	globalHome(t)
	t.Chdir(t.TempDir())
	path := filepath.Join(t.TempDir(), "project.db")
	t.Setenv("PANDORX_DB", path)
	db, err := platsqlite.Open(path, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
}

func enqueueTreeJob(t *testing.T, repo *projectsqlite.DelegateJobRepositorySQLite, id, group, role string) {
	t.Helper()
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{
		ID: id, GroupID: group, Role: role, Provider: "mock", Model: "m", Task: "task " + id,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestJobTreeRendersMixedBatchAndJSON(t *testing.T) {
	db, repo := openJobTreeTestRepo(t)
	ctx := context.Background()
	enqueueTreeJob(t, repo, "cli-root", "", "orchestrator")
	enqueueTreeJob(t, repo, "cli-child", "cli-batch-1", "implementer")
	for batch, row := range map[string][2]string{"cli-batch-1": {"cli-root", "pandorx"}, "cli-batch-2": {"cli-child", "native"}} {
		if _, err := db.DB.ExecContext(ctx, `INSERT INTO delegation_child_decisions(batch_id, parent_job_id, parent_step_id, decision, mode, decided_at)
			VALUES (?, ?, ?, 'approve', ?, ?)`, batch, row[0], "step-"+batch, row[1], time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repo.SealChildBatch(ctx, "cli-batch-2", project.ChildBatchResults{
		Schema: project.ChildBatchResultsSchema, Outcome: project.ChildBatchOutcomeHostOwned,
		Units: []project.ChildBatchUnit{{Ticket: "host-ticket", Role: "implementer", Mode: project.ChildBatchModeNative, AgentID: "agent-9", State: "done"}},
	}); err != nil {
		t.Fatal(err)
	}
	out, err := executeCapability(t, "job", "tree", "cli-root")
	if err != nil {
		t.Fatalf("job tree: %v\n%s", err, out)
	}
	for _, want := range []string{
		"job cli-root depth=0 state=queued role=orchestrator",
		"job cli-child depth=1",
		"batch cli-batch-2 mode=native decision=approve sealed=host_owned",
		"unit host-ticket role=implementer mode=native state=done agent=agent-9",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("job tree output missing %q:\n%s", want, out)
		}
	}
	encoded, err := executeCapability(t, "job", "tree", "cli-root", "--json")
	if err != nil || !strings.Contains(encoded, `"mode": "native"`) || !strings.Contains(encoded, `"outcome": "host_owned"`) {
		t.Fatalf("job tree --json = %s, %v", encoded, err)
	}
	if _, err := executeCapability(t, "job", "tree", "missing-root"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("missing root error = %v", err)
	}
}
func TestInspectChildBatchReportsUnitDispatchAndMode(t *testing.T) {
	_, repo := openJobTreeTestRepo(t)
	proposal := project.ChildDelegationProposal{Mode: "native", Units: []project.ChildDelegationUnit{{Role: "implementer", Ticket: "inspect-ticket"}}}
	inspection, err := inspectChildBatch(context.Background(), repo, "inspect-batch", proposal)
	if err != nil || inspection["mode"] != project.ChildBatchModeNative || inspection["sealed"] != false {
		t.Fatalf("inspection = %+v, %v", inspection, err)
	}
	if units := inspection["units"].([]map[string]string); len(units) != 1 || units[0]["dispatch"] != "missing" {
		t.Fatalf("inspection units = %+v", units)
	}
}
