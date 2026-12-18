package sqlite_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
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

func TestJobStatsRetryBreakdownKeepsUnknowns(t *testing.T) {
	db, repo := openStatsRepo(t)
	ctx := context.Background()
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: "job-retry-stats", Role: "implementer", Provider: "mock", Model: "m", Task: "private prompt", MaxAttempts: 4}); err != nil {
		t.Fatal(err)
	}
	first, err := repo.Claim(ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.StartAttempt(ctx, leaseOf(first), time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	failedAt := time.Now().UTC()
	decision := project.EvaluateDelegateRecovery(project.DelegateRecoveryCauseTransientBeforeEffect, 0)
	detail := project.RetryAfterDetail{Known: true, RetryAfter: 2 * time.Minute, Delay: 90 * time.Second, Jitter: 5 * time.Second, Capped: true}.EventDetail("retry_after")
	if err := repo.ScheduleRetryWithDetail(ctx, leaseOf(first), decision, "transient_before_effect", failedAt, failedAt.Add(decision.Delay), detail); err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(-time.Second)
	if _, err := db.ExecContext(ctx, `UPDATE delegation_jobs SET next_attempt_at = ?, queued_at = ? WHERE id = ?`, due, due, first.ID); err != nil {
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

	stats, err := repo.ReadJobStats(ctx, "job-retry-stats")
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Attempts) != 2 || stats.Attempts[0].Retry != nil {
		t.Fatalf("attempts = %+v, want two rows and no retry before the first", stats.Attempts)
	}
	retry := stats.Attempts[1].Retry
	if retry == nil {
		t.Fatal("second attempt lost the retry breakdown")
	}
	if !retry.Delay.Known || retry.Delay.Value != 90000 ||
		!retry.RetryAfter.Known || retry.RetryAfter.Value != 120000 ||
		!retry.Jitter.Known || retry.Jitter.Value != 5000 ||
		!retry.Capped.Known || !retry.Capped.Value || retry.Source != "retry_after" {
		t.Fatalf("retry breakdown = %+v", retry)
	}
	raw, err := json.Marshal(stats.Attempts[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"retry_after_ms":120000`) || !strings.Contains(string(raw), `"capped":true`) {
		t.Fatalf("retry JSON = %s", raw)
	}

	// A truncated payload is unknown, never zero.
	if _, err := db.ExecContext(ctx, `UPDATE delegation_group_events SET detail = ? WHERE job_id = ? AND cause_code = ?`, `{"delay_ms":90`, first.ID, project.JobEventCauseRetryScheduled); err != nil {
		t.Fatal(err)
	}
	if stats, err = repo.ReadJobStats(ctx, "job-retry-stats"); err != nil {
		t.Fatal(err)
	}
	truncated := stats.Attempts[1].Retry
	if truncated == nil || truncated.Delay.Known || truncated.RetryAfter.Known || truncated.Jitter.Known || truncated.Capped.Known {
		t.Fatalf("truncated retry detail = %+v, want all unknown", truncated)
	}
}

// stepUsagePayload is the minimal sealed-step shape the usage projection reads.
type stepUsagePayload struct {
	TokensIn          int     `json:"tokens_in,omitempty"`
	TokensOut         int     `json:"tokens_out,omitempty"`
	CostUSD           float64 `json:"cost_usd,omitempty"`
	TokensInMeasured  *bool   `json:"tokens_in_measured,omitempty"`
	TokensOutMeasured *bool   `json:"tokens_out_measured,omitempty"`
	CostMeasured      *bool   `json:"cost_measured,omitempty"`
}

func insertJobStep(t *testing.T, db *platsqlite.DB, lineageID, stepID string, sequence int, sealedAt time.Time, payload stepUsagePayload) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	insertRawJobStep(t, db, lineageID, stepID, sequence, sealedAt, string(raw))
}

func insertRawJobStep(t *testing.T, db *platsqlite.DB, lineageID, stepID string, sequence int, sealedAt time.Time, payload string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO lineages (id, flow_name, task, state, status, created_at, payload) VALUES (?, 'flow', 'task', 'approved', 'completed', ?, '{}')`, lineageID, sealedAt); err != nil {
		t.Fatalf("insert lineage %q: %v", lineageID, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO step_records (step_id, lineage_id, sequence, kind, lens, provider, model, identity, started_at, sealed_at, payload) VALUES (?, ?, ?, 'implementer', '', 'mock', 'm', ?, ?, ?, ?)`,
		stepID, lineageID, sequence, stepID, sealedAt, sealedAt, payload); err != nil {
		t.Fatalf("insert step %q: %v", stepID, err)
	}
}

// usageJobSeed is one Job with two attempts on non-overlapping windows. The
// first attempt paused with its own lineage and the second completed with
// another, so the Job lineage set is the union of both.
type usageJobSeed struct {
	db                     *platsqlite.DB
	repo                   *projectsqlite.DelegateJobRepositorySQLite
	first, second          project.DelegateAttempt
	firstStart, firstEnd   time.Time
	secondStart, secondEnd time.Time
}

func seedUsageJob(t *testing.T) usageJobSeed {
	t.Helper()
	db, repo := openStatsRepo(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: "job-usage", Role: "implementer", Provider: "mock", Model: "m", Task: "private prompt", MaxAttempts: 4}); err != nil {
		t.Fatal(err)
	}
	seed := usageJobSeed{db: db, repo: repo, firstStart: now.Add(-10 * time.Minute), firstEnd: now.Add(-8 * time.Minute), secondStart: now.Add(-6 * time.Minute), secondEnd: now.Add(-4 * time.Minute)}
	first, err := repo.Claim(ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.StartAttempt(ctx, leaseOf(first), seed.firstStart); err != nil {
		t.Fatal(err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(first), "private question", "lin-a1", "step-a1"); err != nil {
		t.Fatal(err)
	}
	// Pin the pause at a controlled time instead of racing the clock.
	if _, err := db.ExecContext(ctx, `UPDATE delegation_attempts SET finished_at = ? WHERE id = ?`, seed.firstEnd, first.AttemptID); err != nil {
		t.Fatal(err)
	}
	if err := repo.ResumeWithAnswer(ctx, first.ID, "private answer"); err != nil {
		t.Fatal(err)
	}
	second, err := repo.Claim(ctx, "worker-b", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.StartAttempt(ctx, leaseOf(second), seed.secondStart); err != nil {
		t.Fatal(err)
	}
	if err := repo.Complete(ctx, leaseOf(second), "lin-a2", "step-a2", "private output", seed.secondEnd); err != nil {
		t.Fatal(err)
	}
	attempts, err := repo.ListAttempts(ctx, "job-usage")
	if err != nil || len(attempts) != 2 {
		t.Fatalf("attempts = %d, err = %v", len(attempts), err)
	}
	seed.first, seed.second = attempts[0], attempts[1]
	return seed
}

func TestJobStatsAttributesMeasuredUsageByAttemptAndJobTotal(t *testing.T) {
	seed := seedUsageJob(t)
	measured, unmeasured := true, false
	// An orchestrator step before any claim only contributes to the Job total.
	insertJobStep(t, seed.db, "lin-a1", "step-orch", 1, seed.firstStart.Add(-10*time.Minute), stepUsagePayload{TokensIn: 50, TokensOut: 5, CostUSD: 0.005, TokensInMeasured: &measured, TokensOutMeasured: &measured, CostMeasured: &measured})
	// Attempt 1 (window attribution, no recorded step id/lineage on a retry).
	insertJobStep(t, seed.db, "lin-a1", "step-a1", 2, seed.firstStart.Add(time.Minute), stepUsagePayload{TokensIn: 100, TokensOut: 10, CostUSD: 0.01, TokensInMeasured: &measured, TokensOutMeasured: &measured, CostMeasured: &measured})
	// Attempt 2 (explicit step id) reports input tokens only: the unmeasured
	// output and cost values must never be added.
	insertJobStep(t, seed.db, "lin-a2", "step-a2", 1, seed.secondStart.Add(time.Minute), stepUsagePayload{TokensIn: 200, TokensOut: 999, CostUSD: 9.99, TokensInMeasured: &measured, TokensOutMeasured: &unmeasured, CostMeasured: &unmeasured})
	// A corrupt payload is skipped, not counted as zero.
	insertRawJobStep(t, seed.db, "lin-a1", "step-bad", 3, seed.firstStart.Add(-5*time.Minute), "not-json")

	stats, err := seed.repo.ReadJobStats(context.Background(), "job-usage")
	if err != nil {
		t.Fatal(err)
	}
	if !stats.Usage.TokensIn.Known || stats.Usage.TokensIn.Value != 350 ||
		!stats.Usage.TokensOut.Known || stats.Usage.TokensOut.Value != 15 ||
		!stats.Usage.TotalTokens.Known || stats.Usage.TotalTokens.Value != 365 {
		t.Fatalf("job usage = %+v, want in=350 out=15 total=365", stats.Usage)
	}
	if !stats.Usage.CostUSD.Known || math.Abs(stats.Usage.CostUSD.Value-0.015) > 1e-9 {
		t.Fatalf("job cost = %+v, want 0.015", stats.Usage.CostUSD)
	}
	if stats.Usage.TokensInMeasured != 3 || stats.Usage.TokensOutMeasured != 2 || stats.Usage.CostMeasured != 2 || stats.Usage.Count != 3 {
		t.Fatalf("job usage counts = %+v, want steps=3 measured in/out/cost 3/2/2", stats.Usage)
	}

	first := stats.Attempts[0].Usage
	if first.TokensIn.Value != 100 || first.TokensOut.Value != 10 || first.TokensInMeasured != 1 || first.TokensOutMeasured != 1 {
		t.Fatalf("attempt 1 usage = %+v", first)
	}
	if stats.Attempts[0].UsageAmbiguous {
		t.Fatal("attempt 1 marked ambiguous without overlapping windows")
	}
	second := stats.Attempts[1].Usage
	if !second.TokensIn.Known || second.TokensIn.Value != 200 {
		t.Fatalf("attempt 2 input = %+v, want measured 200", second.TokensIn)
	}
	if second.TokensOut.Known || second.CostUSD.Known {
		t.Fatalf("attempt 2 unmeasured output/cost = %+v/%+v, want unknown", second.TokensOut, second.CostUSD)
	}

	raw, err := json.Marshal(stats)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"tokens_in":350`, `"tokens_out":15`, `"cost_usd":0.015`, `"tokens_out":null`, `"cost_usd":null`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("stats JSON missing %s: %s", want, raw)
		}
	}
	if strings.Contains(string(raw), "private") {
		t.Fatalf("stats JSON leaked job content: %s", raw)
	}

	// A measured zero is a value, not unknown.
	insertJobStep(t, seed.db, "lin-a2", "step-zero", 2, seed.secondStart.Add(2*time.Minute), stepUsagePayload{TokensInMeasured: &measured, TokensOutMeasured: &measured, CostMeasured: &measured})
	stats, err = seed.repo.ReadJobStats(context.Background(), "job-usage")
	if err != nil {
		t.Fatal(err)
	}
	zero := stats.Attempts[1].Usage
	if !zero.TokensIn.Known || zero.TokensIn.Value != 200 || !zero.TokensOut.Known || zero.TokensOut.Value != 0 ||
		!zero.CostUSD.Known || zero.CostUSD.Value != 0 || zero.TokensOutMeasured != 1 || zero.CostMeasured != 1 {
		t.Fatalf("measured zero usage = %+v", zero)
	}
}

func TestJobStatsMarksOverlappingAttemptWindowsAmbiguous(t *testing.T) {
	seed := seedUsageJob(t)
	measured := true
	insertJobStep(t, seed.db, "lin-a1", "step-a1", 1, seed.firstStart.Add(time.Minute), stepUsagePayload{TokensIn: 100, TokensInMeasured: &measured})
	insertJobStep(t, seed.db, "lin-a2", "step-a2", 1, seed.secondStart.Add(time.Minute), stepUsagePayload{TokensIn: 200, TokensInMeasured: &measured})

	// Move attempt 2's start inside attempt 1's window and seal a step in the
	// overlap: neither attempt may claim or split it.
	overlapStart := seed.firstEnd.Add(-time.Minute)
	if _, err := seed.db.ExecContext(context.Background(), `UPDATE delegation_attempts SET started_at = ? WHERE id = ?`, overlapStart, seed.second.ID); err != nil {
		t.Fatal(err)
	}
	insertJobStep(t, seed.db, "lin-a2", "step-overlap", 2, seed.firstEnd.Add(-30*time.Second), stepUsagePayload{TokensIn: 7, TokensInMeasured: &measured})

	stats, err := seed.repo.ReadJobStats(context.Background(), "job-usage")
	if err != nil {
		t.Fatal(err)
	}
	for i, attempt := range stats.Attempts {
		if !attempt.UsageAmbiguous {
			t.Fatalf("attempt %d not marked ambiguous: %+v", i+1, attempt)
		}
		if attempt.Usage.TokensIn.Known || attempt.Usage.TokensInMeasured != 0 {
			t.Fatalf("attempt %d kept usage across an overlap: %+v", i+1, attempt.Usage)
		}
	}
	// The Job total comes from the lineage, so it still includes every step.
	if !stats.Usage.TokensIn.Known || stats.Usage.TokensIn.Value != 307 || stats.Usage.Count != 3 {
		t.Fatalf("job usage across overlap = %+v, want in=307 steps=3", stats.Usage)
	}
}
