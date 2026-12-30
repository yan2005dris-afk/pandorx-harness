package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

func TestDelegateWaitRequiresBackground(t *testing.T) {
	_, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "fixture", "--wait")
	if err == nil || !strings.Contains(err.Error(), "--wait requires --background") {
		t.Fatalf("expected --wait requires --background, got %v", err)
	}
}

func TestDelegateBackgroundWaitReturnsFinalJobResult(t *testing.T) {
	globalHome(t)
	work := t.TempDir()
	t.Chdir(work)
	t.Setenv("PANDORX_DB", "")
	t.Setenv("PANDORX_NO_AUTOSTART", "1")
	if _, err := executeCapability(t, "delegation", "allow", "--global", "--reason", "fixture"); err != nil {
		t.Fatal(err)
	}
	delegateTestCatalog(t)

	prevPoll := jobWaitPollInterval
	jobWaitPollInterval = 15 * time.Millisecond
	t.Cleanup(func() { jobWaitPollInterval = prevPoll })

	// Simulate an ephemeral worker completing the queued job shortly after enqueue.
	done := make(chan error, 1)
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			db, err := sqlite.Open(delegateDBPath(work), sqlite.ScopeWorkspace)
			if err == nil {
				repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
				list, listErr := repo.List(context.Background(), string(jobs.DelegateJobQueued))
				if listErr == nil && len(list) == 1 {
					svc := jobs.NewService(repo)
					claimed, claimErr := svc.Claim(context.Background(), "test-worker", time.Minute)
					if claimErr == nil && claimed != nil {
						lease := jobs.Lease{
							JobID:      claimed.ID,
							WorkerID:   claimed.ClaimedBy,
							Generation: claimed.LeaseGeneration,
							AttemptID:  claimed.AttemptID,
						}
						completeErr := svc.Complete(context.Background(), lease, "lin-wait-1", "step-wait-1", "done via wait", time.Now().UTC())
						_ = db.Close()
						done <- completeErr
						return
					}
				}
				_ = db.Close()
			}
			time.Sleep(15 * time.Millisecond)
		}
		done <- context.DeadlineExceeded
	}()

	out, err := executeCapability(t, "delegate", "--role", "implementer", "--task", "finish and return", "--background", "--wait")
	if err != nil {
		t.Fatalf("delegate --background --wait: %v\n%s", err, out)
	}
	if workerErr := <-done; workerErr != nil {
		t.Fatalf("simulated worker failed: %v", workerErr)
	}

	var result struct {
		JobID  string `json:"job_id"`
		State  string `json:"state"`
		Output string `json:"output"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("invalid JSON from --wait: %v\n%s", err, out)
	}
	if result.JobID == "" || result.State != "done" || result.Output != "done via wait" {
		t.Fatalf("unexpected wait result = %+v", result)
	}
}
