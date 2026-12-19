package delegation

import (
	"context"
	"testing"
	"time"

	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func TestJobStatusReportsHeartbeatActivityAgeAndReview(t *testing.T) {
	logDir := t.TempDir()
	if err := delegate_jobs.AppendJobLogInDir(logDir, "job-1", "▸ go test ./..."); err != nil {
		t.Fatal(err)
	}
	sink := newMemorySink()
	sink.Save(context.Background(), &orchdomain.Lineage{
		ID: "lin_9", Task: "t", State: domain.StateApproved, Status: orchdomain.StatusApproved,
	})
	jobs := newMemJobStore(
		project.DelegateJob{ID: "job-1", State: string(project.DelegateJobRunning), Role: "implementer",
			Provider: "junie", Model: "m", LeaseExpiresAt: time.Now().Add(10 * time.Minute)},
		project.DelegateJob{ID: "job-2", State: string(project.DelegateJobRunning), LeaseExpiresAt: time.Now().Add(-time.Minute)},
		project.DelegateJob{ID: "job-3", State: string(project.DelegateJobDone), LineageID: "lin_9"},
		project.DelegateJob{ID: "job-4", State: string(project.DelegateJobCancelled), CancelReason: "human_requested: deploy freeze"},
	)
	cfg := Config{Jobs: jobs, Sink: sink, JobLogDir: logDir}

	live, err := TaskStatus(context.Background(), cfg, "job", "job-1")
	if err != nil {
		t.Fatal(err)
	}
	if live.Heartbeat == nil || !live.Heartbeat.Alive || live.Heartbeat.LeaseExpiresAt.IsZero() {
		t.Fatalf("heartbeat = %+v, want alive", live.Heartbeat)
	}
	if live.LastActivityAt == nil || time.Since(*live.LastActivityAt) > time.Minute {
		t.Fatalf("last_activity_at = %v, want the log's write time", live.LastActivityAt)
	}

	stale, _ := TaskStatus(context.Background(), cfg, "job", "job-2")
	if stale.Heartbeat == nil || stale.Heartbeat.Alive {
		t.Fatalf("expired lease heartbeat = %+v, want not alive", stale.Heartbeat)
	}

	done, _ := TaskStatus(context.Background(), cfg, "job", "job-3")
	if done.Heartbeat != nil {
		t.Fatal("a finished job has no heartbeat")
	}
	if done.Review != string(orchdomain.StatusApproved) {
		t.Fatalf("review = %q, want the lineage verdict", done.Review)
	}
	cancelled, _ := TaskStatus(context.Background(), cfg, "job", "job-4")
	if cancelled.CancelReason != "human_requested: deploy freeze" {
		t.Fatalf("cancel reason = %q, want the stored motive", cancelled.CancelReason)
	}
}

func TestStatusSourceOf(t *testing.T) {
	for id, want := range map[string]string{"job-1796": "job", "lin_001": "lineage", "2ab0008118098a96": "lineage"} {
		if got := StatusSourceOf(id); got != want {
			t.Fatalf("StatusSourceOf(%q) = %q, want %q", id, got, want)
		}
	}
}

// TestTaskStatusLineageReportsExecutionBudget pins ADR 0046 D7 on status.
func TestTaskStatusLineageReportsExecutionBudget(t *testing.T) {
	sink := newMemorySink()
	if err := sink.Save(context.Background(), &orchdomain.Lineage{
		ID: "lin-exec", Task: "t", State: domain.StateImplementing,
		ExecutionBudget: domain.ExecutionBudget{MaxTokens: 100, MaxTurns: 4},
		Steps:           []*orchdomain.StepRecord{{StepID: "s1", EstimatedTokens: 40}, {StepID: "s2"}},
	}); err != nil {
		t.Fatal(err)
	}
	out, err := TaskStatus(context.Background(), Config{Sink: sink}, "lineage", "lin-exec")
	if err != nil {
		t.Fatal(err)
	}
	if out.ExecutionBudget == nil || out.ExecutionBudget.Remaining.MaxTokens != 60 ||
		out.ExecutionBudget.Remaining.MaxTurns != 2 || out.ExecutionBudget.Used.Unverified != 1 {
		t.Fatalf("execution budget = %+v, want the declared budget minus the known spend", out.ExecutionBudget)
	}
}
