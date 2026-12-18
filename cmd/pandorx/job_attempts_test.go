package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobAttemptsAndEventDetailCommands(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	detail := `{"delay_ms":90000,"capped":true,"jitter_ms":5000,"source":"retry_after","retry_after_ms":120000}`
	if err := repo.Enqueue(ctx, &project.DelegateJob{ID: "cli-attempts", Role: "implementer", Task: "private prompt", State: "queued", MaxAttempts: 4}); err != nil {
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
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PANDORX_DB", dbPath)
	workspace := t.TempDir()

	text := runJobCommand(t, "attempts", "cli-attempts", "--workspace", workspace)
	for _, want := range []string{"attempts=2", "attempt 1 id=" + first.AttemptID, "attempt 2 id=" + second.AttemptID, "provider=unknown", "wait_to_start=", "execution=", "total=", "tokens_in=unknown", "cost_usd=unknown"} {
		if !strings.Contains(text, want) {
			t.Fatalf("attempts text missing %q: %s", want, text)
		}
	}

	raw := runJobCommand(t, "attempts", "cli-attempts", "--workspace", workspace, "--json")
	var views []jobAttemptView
	if err := json.Unmarshal([]byte(raw), &views); err != nil {
		t.Fatalf("decode attempts JSON: %v (%s)", err, raw)
	}
	if len(views) != 2 || views[0].AttemptID != first.AttemptID || views[1].AttemptID != second.AttemptID {
		t.Fatalf("attempt views = %+v", views)
	}
	if views[0].LeaseGeneration != first.LeaseGeneration || views[1].LeaseGeneration != second.LeaseGeneration {
		t.Fatalf("attempt generations = %d/%d", views[0].LeaseGeneration, views[1].LeaseGeneration)
	}
	if views[0].Provider != delegate_jobs.UnknownText || views[0].Model != delegate_jobs.UnknownText {
		t.Fatalf("unrecorded provider/model = %q/%q, want unknown", views[0].Provider, views[0].Model)
	}
	if !views[1].WaitToStart.Known || !views[1].Execution.Known || !views[1].Total.Known {
		t.Fatalf("durations = %+v/%+v/%+v, want measured", views[1].WaitToStart, views[1].Execution, views[1].Total)
	}
	if views[0].Usage.TokensIn.Known || views[0].Usage.CostUSD.Known {
		t.Fatalf("usage without sealed steps = %+v, want unknown", views[0].Usage)
	}
	for _, output := range []string{text, raw} {
		if strings.Contains(output, "private prompt") || strings.Contains(output, "private output") {
			t.Fatalf("attempts output leaked job content: %s", output)
		}
	}

	events := runJobCommand(t, "events", "cli-attempts", "--workspace", workspace)
	if !strings.Contains(events, "cause=retry_scheduled") || !strings.Contains(events, "detail="+detail) {
		t.Fatalf("events text hides the retry detail: %s", events)
	}
	if strings.Contains(events, "private prompt") {
		t.Fatalf("events text leaked job content: %s", events)
	}
}

func runJobCommand(t *testing.T, args ...string) string {
	t.Helper()
	cmd := newJobCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("job %v: %v (%s)", args, err, out.String())
	}
	return out.String()
}
