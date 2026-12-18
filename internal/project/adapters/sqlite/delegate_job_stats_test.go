package sqlite_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func openStatsRepo(t *testing.T) (*platsqlite.DB, *projectsqlite.DelegateJobRepositorySQLite) {
	t.Helper()
	db, err := platsqlite.Open(newTestDBPath(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
}

func TestJobStatsProjectsAttemptsCausesUnknownsAndStableJSON(t *testing.T) {
	db, repo := openStatsRepo(t)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: "job-stats", Role: "implementer", Provider: "mock", Model: "m", Task: "private prompt"}); err != nil {
		t.Fatal(err)
	}
	first, err := repo.Claim(ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.StartAttempt(ctx, leaseOf(first), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(first), "private question", "lineage-1", "step-1"); err != nil {
		t.Fatal(err)
	}
	if err := repo.ResumeWithAnswer(ctx, first.ID, "private answer"); err != nil {
		t.Fatal(err)
	}
	second, err := repo.Claim(ctx, "worker-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.StartAttempt(ctx, leaseOf(second), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Complete(ctx, leaseOf(second), "lineage-2", "step-2", "private output", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	// Pin the pause two seconds before the resume instead of racing the clock.
	var resumedAt time.Time
	if err := db.QueryRowContext(ctx, `SELECT created_at FROM delegation_group_events WHERE job_id = ? AND cause_code = ?`, first.ID, project.JobEventCauseHumanAnswer).Scan(&resumedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE delegation_group_events SET created_at = ? WHERE job_id = ? AND cause_code = ?`, resumedAt.Add(-2*time.Second), first.ID, project.JobEventCauseNeedsInput); err != nil {
		t.Fatal(err)
	}

	stats, err := repo.ReadJobStats(ctx, "job-stats")
	if err != nil {
		t.Fatal(err)
	}
	if !stats.AttemptCount.Known || stats.AttemptCount.Value != 2 || len(stats.Attempts) != 2 {
		t.Fatalf("attempts = %+v (%d rows)", stats.AttemptCount, len(stats.Attempts))
	}
	if stats.Attempts[0].AttemptID != first.AttemptID || stats.Attempts[0].Number != 1 || stats.Attempts[1].AttemptID != second.AttemptID {
		t.Fatalf("attempt identity = %+v", stats.Attempts)
	}
	if stats.Attempts[0].Provider != delegate_jobs.UnknownText || stats.Attempts[0].Model != delegate_jobs.UnknownText {
		t.Fatalf("paused attempt provider/model = %q/%q, want unknown", stats.Attempts[0].Provider, stats.Attempts[0].Model)
	}
	if !stats.Attempts[0].Execution.Known || !stats.Attempts[1].Execution.Known {
		t.Fatalf("execution = %+v/%+v, want measured for both attempts", stats.Attempts[0].Execution, stats.Attempts[1].Execution)
	}
	if !stats.HumanWait.Known || stats.HumanWait.Value < 2000 {
		t.Fatalf("human wait = %+v, want at least the pause window", stats.HumanWait)
	}
	if !stats.Attempts[1].QueueWait.Known || stats.Attempts[1].QueueWait.Value >= stats.HumanWait.Value {
		t.Fatalf("resumed queue wait = %+v, want claimed_at - resume event (human wait %+v)", stats.Attempts[1].QueueWait, stats.HumanWait)
	}
	if stats.LeaseRecovery.Known || stats.HeartbeatFailures.Known {
		t.Fatalf("unmeasurable metrics = %+v/%+v, want unknown", stats.LeaseRecovery, stats.HeartbeatFailures)
	}
	counts := map[string]int64{}
	for _, cause := range stats.CauseCounts {
		counts[cause.Cause] = cause.Count
	}
	for cause, want := range map[string]int64{project.JobEventCauseCreated: 1, project.JobEventCauseClaimed: 2, project.JobEventCauseNeedsInput: 1, project.JobEventCauseHumanAnswer: 1, project.JobEventCauseCompleted: 1} {
		if counts[cause] != want {
			t.Fatalf("cause %q = %d, want %d (all: %+v)", cause, counts[cause], want, counts)
		}
	}
	// A missing timestamp keeps the attempt and its total unknown.
	if _, err := db.ExecContext(ctx, `UPDATE delegation_attempts SET started_at = NULL WHERE id = ?`, second.AttemptID); err != nil {
		t.Fatal(err)
	}
	if stats, err = repo.ReadJobStats(ctx, "job-stats"); err != nil {
		t.Fatal(err)
	}
	if stats.Attempts[1].Execution.Known || stats.Execution.Known {
		t.Fatalf("execution without started_at = %+v/%+v, want unknown", stats.Attempts[1].Execution, stats.Execution)
	}
	raw, err := json.Marshal(stats)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := json.Marshal(stats); string(raw) != string(again) {
		t.Fatalf("stats JSON is not stable: %s vs %s", raw, again)
	}
	if !strings.Contains(string(raw), `"lease_recovery_count":null`) || !strings.Contains(string(raw), `"heartbeat_failure_count":null`) {
		t.Fatalf("unknown metrics were not encoded as null: %s", raw)
	}
	for _, content := range []string{"private prompt", "private answer", "private output"} {
		if strings.Contains(string(raw), content) {
			t.Fatalf("stats JSON leaked %q: %s", content, raw)
		}
	}
}

func TestJobStatsUnknownJobIsNotFound(t *testing.T) {
	_, repo := openStatsRepo(t)
	if _, err := repo.ReadJobStats(context.Background(), "missing-job"); !errors.Is(err, delegate_jobs.ErrNotFound) {
		t.Fatalf("ReadJobStats missing job = %v, want ErrNotFound", err)
	}
}
