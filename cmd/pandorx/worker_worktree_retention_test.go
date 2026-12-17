package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// newRetentionWorktree creates a real worktree in a throwaway repository so
// the retention policy is exercised against the same Git operations the
// worker uses.
func newRetentionWorktree(t *testing.T, jobID string) (string, *run_flow.JobWorktree) {
	t.Helper()
	repo := initGitRepo(t)
	t.Setenv("PANDORX_WORKTREE_DIR", t.TempDir())
	wt, err := run_flow.NewWorktreeManager(repo).Create(context.Background(), jobID)
	if err != nil {
		t.Fatalf("create worktree: %v", err)
	}
	return repo, wt
}

func TestCancelledWorktreePreserveKeepsWorktreeAndBranch(t *testing.T) {
	ctx := context.Background()
	repo, wt := newRetentionWorktree(t, "job-cancel-preserve")
	if err := os.WriteFile(filepath.Join(wt.Dir, "marker.txt"), []byte("partial work\n"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	state, err := cancelledWorktreeState(ctx, wt, run_flow.WorktreeRetentionPreserve, false, false)
	if err != nil || state != "preserved" {
		t.Fatalf("cancelledWorktreeState(preserve) = %q, %v; want preserved", state, err)
	}
	if _, err := os.Stat(wt.Dir); err != nil {
		t.Fatalf("preserve removed the worktree: %v", err)
	}
	if got := strings.TrimSpace(runGit(t, repo, "branch", "--list", wt.Branch)); got == "" {
		t.Fatalf("preserve deleted the branch %q", wt.Branch)
	}
}

func TestCancelledWorktreeCleanupRemovesEmptyWorktreeAndBranch(t *testing.T) {
	ctx := context.Background()
	repo, wt := newRetentionWorktree(t, "job-cancel-cleanup")

	state, err := cancelledWorktreeState(ctx, wt, run_flow.WorktreeRetentionCleanup, false, false)
	if err != nil || state != "cleaned" {
		t.Fatalf("cancelledWorktreeState(cleanup) = %q, %v; want cleaned", state, err)
	}
	if _, err := os.Stat(wt.Dir); !os.IsNotExist(err) {
		t.Fatalf("cleanup left the worktree %q: %v", wt.Dir, err)
	}
	if got := strings.TrimSpace(runGit(t, repo, "branch", "--list", wt.Branch)); got != "" {
		t.Fatalf("cleanup left the empty branch %q", wt.Branch)
	}
}

func TestCancelledWorktreeCleanupPersistsWorkBeforeRemoval(t *testing.T) {
	ctx := context.Background()
	repo, wt := newRetentionWorktree(t, "job-cancel-cleanup-work")
	if err := os.WriteFile(filepath.Join(wt.Dir, "marker.txt"), []byte("work to keep\n"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	state, err := cancelledWorktreeState(ctx, wt, run_flow.WorktreeRetentionCleanup, false, false)
	if err != nil || state != "cleaned" {
		t.Fatalf("cancelledWorktreeState(cleanup) = %q, %v; want cleaned", state, err)
	}
	if _, err := os.Stat(wt.Dir); !os.IsNotExist(err) {
		t.Fatalf("cleanup left the worktree %q: %v", wt.Dir, err)
	}
	if got := strings.TrimSpace(runGit(t, repo, "show", wt.Branch+":marker.txt")); got != "work to keep" {
		t.Fatalf("cleanup discarded the work of the branch: %q", got)
	}
	if _, err := os.Stat(filepath.Join(repo, ".pandorx", "worktrees", "job-cancel-cleanup-work.patch")); err != nil {
		t.Fatalf("cleanup did not write the patch of the work: %v", err)
	}
}

func TestCancelledWorktreeCleanupNeverRemovesDurableWorktrees(t *testing.T) {
	for _, tc := range []struct {
		name          string
		keepForReview bool
		ticket        bool
	}{
		{name: "review pause keeps the worktree", keepForReview: true},
		{name: "ticket keeps the worktree", ticket: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			_, wt := newRetentionWorktree(t, "job-cancel-durable")
			state, err := cancelledWorktreeState(ctx, wt, run_flow.WorktreeRetentionCleanup, tc.keepForReview, tc.ticket)
			if err != nil || state != "preserved" {
				t.Fatalf("cancelledWorktreeState(cleanup, durable) = %q, %v; want preserved", state, err)
			}
			if _, err := os.Stat(wt.Dir); err != nil {
				t.Fatalf("a durable worktree was removed: %v", err)
			}
		})
	}
}

func TestCancelledWorktreeCleanupFailureIsReportedNotFatal(t *testing.T) {
	ctx := context.Background()
	repo, wt := newRetentionWorktree(t, "job-cancel-cleanup-failure")
	// Break the parent repository so the Git cleanup cannot run.
	if err := os.RemoveAll(repo); err != nil {
		t.Fatalf("remove repository: %v", err)
	}

	state, err := cancelledWorktreeState(ctx, wt, run_flow.WorktreeRetentionCleanup, false, false)
	if state != "cleanup_failed" || err == nil {
		t.Fatalf("cancelledWorktreeState(failing cleanup) = %q, %v; want cleanup_failed with an error", state, err)
	}
	line := worktreeRetentionLine("job-cancel-cleanup-failure", state, wt, err)
	if !strings.Contains(line, "worktree_state=cleanup_failed") || !strings.Contains(line, "error=") {
		t.Fatalf("cleanup failure line = %q, want the state and the error", line)
	}
}

// TestExecuteJobCancellationWorktreeRetention checks the worker wiring: the
// default keeps the transient worktree of a cancelled job, and the cleanup
// policy removes it only after the cancellation is confirmed.
func TestExecuteJobCancellationWorktreeRetention(t *testing.T) {
	for _, tc := range []struct {
		name       string
		retention  run_flow.WorktreeRetention
		wantExists bool
	}{
		{name: "preserve by default", wantExists: true},
		{name: "cleanup removes", retention: run_flow.WorktreeRetentionCleanup},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			provider := newLeaseCancellationProvider()
			cfg, cmd, jobSvc, repoB, _ := newWorkerLeaseFixture(t, provider)
			t.Cleanup(provider.finish)
			initWorkerGitWorkspace(t, cfg.WorkspaceDir)
			t.Setenv("PANDORX_WORKTREE_DIR", t.TempDir())
			cfg.WorktreeRetention = tc.retention

			job := enqueueAndClaimWorkerLeaseJob(t, ctx, jobSvc, "job-cancel-retention", "worker-a", 150*time.Millisecond)
			finished := make(chan error, 1)
			go func() { finished <- executeJob(ctx, cmd, cfg, jobSvc, job, 150*time.Millisecond) }()
			waitWorkerLeaseSignal(t, provider.started, "provider start")
			if _, err := delegate_jobs.NewService(repoB).RequestCancellation(ctx, job.ID, ""); err != nil {
				t.Fatalf("request cancellation: %v", err)
			}
			waitWorkerLeaseCause(t, provider.canceled)
			provider.finish()
			if err := waitWorkerLeaseResult(t, finished); err != nil {
				t.Fatalf("executeJob after confirmed cancellation: %v", err)
			}

			got, err := jobSvc.Get(ctx, job.ID)
			if err != nil || got.State != string(project.DelegateJobCancelled) {
				t.Fatalf("job after cancellation = %+v, %v; want cancelled", got, err)
			}
			wtDir := wtDirForJobWithTask(cfg.WorkspaceDir, job.ID, job.Task)
			_, statErr := os.Stat(wtDir)
			if tc.wantExists && statErr != nil {
				t.Fatalf("default retention removed the worktree %q: %v", wtDir, statErr)
			}
			if !tc.wantExists && !os.IsNotExist(statErr) {
				t.Fatalf("cleanup retention left the worktree %q: %v", wtDir, statErr)
			}
		})
	}
}
