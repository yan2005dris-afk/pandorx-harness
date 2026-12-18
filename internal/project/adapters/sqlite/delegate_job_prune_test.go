package sqlite_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func mustExec(t *testing.T, db *platsqlite.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// seedPruneJob enqueues and claims one Job so it owns an attempt and two
// events, then forces a state and ages its whole history to at.
func seedPruneJob(t *testing.T, db *platsqlite.DB, repo *projectsqlite.DelegateJobRepositorySQLite, id, state, groupID string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: id, GroupID: groupID, Role: "implementer", Provider: "mock", Model: "m", Task: "private prompt"}); err != nil {
		t.Fatalf("enqueue %s: %v", id, err)
	}
	claimed, err := repo.Claim(ctx, "worker-"+id, time.Minute)
	if err != nil || claimed == nil || claimed.ID != id {
		t.Fatalf("claim %s = %+v/%v", id, claimed, err)
	}
	mustExec(t, db, `UPDATE delegation_jobs SET state = ?, created_at = ?, finished_at = ? WHERE id = ?`, state, at, at, id)
	mustExec(t, db, `UPDATE delegation_group_events SET created_at = ? WHERE job_id = ?`, at, id)
	mustExec(t, db, `UPDATE delegation_attempts SET claimed_at = ?, finished_at = ? WHERE job_id = ?`, at, at, id)
}

func TestPruneJobsDryRunApplyAndProtections(t *testing.T) {
	db, repo := openStatsRepo(t)
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.Add(-48 * time.Hour)
	cutoff := now.Add(-24 * time.Hour)

	seedPruneJob(t, db, repo, "old-failed", "failed", "", old)
	seedPruneJob(t, db, repo, "recent-done", "done", "", now.Add(-time.Hour))
	seedPruneJob(t, db, repo, "old-parent", "failed", "", old)
	mustExec(t, db, `INSERT INTO delegation_child_decisions
		(batch_id, parent_job_id, parent_step_id, decision, decided_at, mode, results_json)
		VALUES ('batch-parent', 'old-parent', 'step-parent', 'approve', ?, 'pandorx', 'sealed')`, old)
	seedPruneJob(t, db, repo, "old-group-row", "failed", "", old)
	mustExec(t, db, `INSERT INTO delegation_job_groups (id, authorize_pr_review, created_at) VALUES (?, 0, ?)`, "old-group-row", old)
	seedPruneJob(t, db, repo, "open-child", "failed", "batch-open", old)
	seedPruneJob(t, db, repo, "open-sibling", "running", "batch-open", old)

	want := projectsqlite.PruneReport{Jobs: 1, Attempts: 1, Events: 2}
	report, err := repo.PruneJobs(ctx, cutoff, false)
	if err != nil {
		t.Fatal(err)
	}
	if report.Jobs != want.Jobs || report.Attempts != want.Attempts || report.Events != want.Events || report.Applied {
		t.Fatalf("dry run = %+v, want %+v not applied", report, want)
	}
	for _, id := range []string{"old-failed"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Fatalf("dry run removed %s: %v", id, err)
		}
	}

	report, err = repo.PruneJobs(ctx, cutoff, true)
	if err != nil {
		t.Fatal(err)
	}
	if report.Jobs != want.Jobs || report.Attempts != want.Attempts || report.Events != want.Events || !report.Applied {
		t.Fatalf("apply = %+v, want %+v applied", report, want)
	}
	for _, id := range []string{"old-failed"} {
		if _, err := repo.Get(ctx, id); !errors.Is(err, delegate_jobs.ErrNotFound) {
			t.Fatalf("%s survived: %v", id, err)
		}
	}
	for _, id := range []string{"recent-done", "old-parent", "old-group-row", "open-child", "open-sibling"} {
		if _, err := repo.Get(ctx, id); err != nil {
			t.Fatalf("apply removed protected %s: %v", id, err)
		}
	}
	var decisions, groups int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM delegation_child_decisions), (SELECT COUNT(*) FROM delegation_job_groups)`).Scan(&decisions, &groups); err != nil {
		t.Fatal(err)
	}
	if decisions != 1 || groups != 2 {
		t.Fatalf("ledger rows after prune = %d decisions/%d groups, want 1/2", decisions, groups)
	}
	if report, err = repo.PruneJobs(ctx, cutoff, true); err != nil || report.Jobs != 0 || report.Attempts != 0 || report.Events != 0 {
		t.Fatalf("second apply = %+v/%v, want idempotent zero", report, err)
	}
}

func TestPruneJobsRacesClaimOnTwoConnections(t *testing.T) {
	path := newTestDBPath(t)
	first, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	second, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(first.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(second.DB)
	ctx := context.Background()
	now := time.Now().UTC()
	seedPruneJob(t, first, repoA, "old-terminal", "failed", "", now.Add(-48*time.Hour))
	if err := repoA.Enqueue(ctx, &project.DelegateJob{ID: "queued-race", Role: "implementer", Provider: "mock", Model: "m", Task: "t"}); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var report projectsqlite.PruneReport
	var pruneErr, claimErr error
	var claimed *project.DelegateJob
	wg.Add(2)
	go func() {
		defer wg.Done()
		report, pruneErr = repoA.PruneJobs(ctx, now.Add(-24*time.Hour), true)
	}()
	go func() {
		defer wg.Done()
		claimed, claimErr = repoB.Claim(ctx, "worker-race", time.Minute)
	}()
	wg.Wait()
	if pruneErr != nil {
		t.Fatalf("prune: %v", pruneErr)
	}
	if claimErr != nil {
		t.Fatalf("claim: %v", claimErr)
	}
	if report.Jobs != 1 || report.Attempts != 1 || report.Events != 2 {
		t.Fatalf("prune = %+v, want the terminal Job", report)
	}
	if claimed == nil || claimed.ID != "queued-race" {
		t.Fatalf("claim = %+v, want queued-race", claimed)
	}
	if claimed.AttemptID == "" {
		t.Fatal("claimed Job has no durable attempt")
	}
	if _, err := repoA.Get(ctx, "old-terminal"); !errors.Is(err, delegate_jobs.ErrNotFound) {
		t.Fatalf("terminal Job survived: %v", err)
	}
}
