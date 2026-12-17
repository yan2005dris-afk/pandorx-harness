package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobWaitGroupReturnsAlreadyCompletedGroupWithCursorAndMetrics(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Chdir(workspace)
	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	authorizeReviews := true
	job := &project.DelegateJob{
		ID: "job-group-wait", GroupID: "group-wait", AuthorizePRReview: &authorizeReviews,
		Role: "implementer", Provider: "mock", Model: "m", Task: "fix issue 468", TicketID: "issue-468",
	}
	if err := repo.Enqueue(context.Background(), job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	initial, err := repo.ListGroupEvents(context.Background(), "group-wait", 0, 10)
	if err != nil || len(initial) != 1 {
		t.Fatalf("initial events = %+v, %v", initial, err)
	}
	claimed, err := repo.Claim(context.Background(), "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := repo.Complete(context.Background(), leaseOf(claimed), "lineage-468", "step-1", "finished", time.Now().UTC()); err != nil {
		t.Fatalf("complete: %v", err)
	}

	cmd := newJobWaitCmd()
	var output bytes.Buffer
	cmd.SetOut(&output)
	cmd.SetArgs([]string{"--group", "group-wait", "--cursor", "1", "--json", "--timeout", "3s"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("wait command: %v", err)
	}

	var result groupWaitOutput
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatalf("decode group wait JSON %q: %v", output.String(), err)
	}
	if result.GroupID != "group-wait" || !result.Complete || result.Cursor <= initial[0].Cursor {
		t.Fatalf("group wait result = %+v", result)
	}
	if len(result.Events) != 2 || result.Events[len(result.Events)-1].State != string(project.DelegateJobDone) || result.Events[len(result.Events)-1].LineageID != "lineage-468" {
		t.Fatalf("group wait events = %+v", result.Events)
	}
	if len(result.Jobs) != 1 || result.Jobs[0].ID != job.ID || result.Jobs[0].Output != "finished" {
		t.Fatalf("group wait job results = %+v", result.Jobs)
	}
	if result.Metrics.CoordinatorProviderCalls != 0 || result.Metrics.CoordinatorTokensIn != 0 || result.Metrics.CoordinatorTokensOut != 0 || result.Metrics.ImplementationReviewUsageAvailable {
		t.Fatalf("group wait metrics = %+v", result.Metrics)
	}
}

func TestWaitForGroupWakesOnCompletion(t *testing.T) {
	ctx := context.Background()
	dbPath, repo, job := newGroupWaitTestRepo(t, "job-complete", "group-complete")
	initial, err := repo.ListGroupEvents(ctx, "group-complete", 0, 10)
	if err != nil || len(initial) != 1 {
		t.Fatalf("initial events = %+v, %v", initial, err)
	}
	ready := make(chan struct{}, 1)
	groups := groupWaitReadyRepository{GroupRepository: repo, ready: ready}
	type waitResult struct {
		output groupWaitOutput
		err    error
	}
	done := make(chan waitResult, 1)
	go func() {
		output, err := waitForGroup(ctx, dbPath, groups, "group-complete", initial[0].Cursor)
		done <- waitResult{output: output, err: err}
	}()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("group wait did not perform its initial job read")
	}

	claimed, err := repo.Claim(ctx, "worker-1", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := repo.Complete(ctx, leaseOf(claimed), "lineage-complete", "step-1", "finished", time.Now().UTC()); err != nil {
		t.Fatalf("complete: %v", err)
	}

	var result groupWaitOutput
	select {
	case waited := <-done:
		result = waited.output
		if waited.err != nil {
			t.Fatalf("wait for group completion: %v", waited.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("group wait did not wake for completion")
	}
	if !result.Complete || result.Cursor <= initial[0].Cursor || len(result.Events) < 1 || result.Events[len(result.Events)-1].State != string(project.DelegateJobDone) || result.Events[len(result.Events)-1].LineageID != "lineage-complete" {
		t.Fatalf("group wait result = %+v", result)
	}
	if result.Metrics.WaitNotifications == 0 {
		t.Fatalf("group wait returned without observing a database notification: %+v", result.Metrics)
	}
	if len(result.Jobs) != 1 || result.Jobs[0].ID != job.ID || result.Jobs[0].Output != "finished" {
		t.Fatalf("group wait jobs = %+v", result.Jobs)
	}
}

func TestWaitForGroupReturnsWhenJobNeedsAttention(t *testing.T) {
	for _, state := range []project.DelegateJobState{project.DelegateJobNeedsInput, project.DelegateJobAwaitingReviewApproval} {
		t.Run(string(state), func(t *testing.T) {
			ctx := context.Background()
			groupID := "group-" + string(state)
			dbPath, repo, job := newGroupWaitTestRepo(t, "job-"+string(state), groupID)
			initial, err := repo.ListGroupEvents(ctx, groupID, 0, 10)
			if err != nil || len(initial) != 1 {
				t.Fatalf("initial events = %+v, %v", initial, err)
			}
			ready := make(chan struct{}, 1)
			groups := groupWaitReadyRepository{GroupRepository: repo, ready: ready}
			type waitResult struct {
				output groupWaitOutput
				err    error
			}
			done := make(chan waitResult, 1)
			go func() {
				output, err := waitForGroup(ctx, dbPath, groups, groupID, initial[0].Cursor)
				done <- waitResult{output: output, err: err}
			}()
			select {
			case <-ready:
			case <-time.After(time.Second):
				t.Fatal("group wait did not perform its initial job read")
			}
			claimed, err := repo.Claim(ctx, "worker-1", time.Minute)
			if err != nil {
				t.Fatalf("claim: %v", err)
			}
			switch state {
			case project.DelegateJobNeedsInput:
				err = repo.PauseNeedsInput(ctx, leaseOf(claimed), "Which option?", "lineage", "step")
			case project.DelegateJobAwaitingReviewApproval:
				err = repo.PauseAwaitingReview(ctx, leaseOf(claimed), "lineage", "step", "completed")
			}
			if err != nil {
				t.Fatalf("pause job in %s: %v", state, err)
			}

			var result groupWaitOutput
			select {
			case waited := <-done:
				result = waited.output
				if waited.err != nil {
					t.Fatalf("wait for group attention: %v", waited.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("group wait did not wake for attention")
			}
			if result.Complete || result.Cursor <= initial[0].Cursor || len(result.Events) == 0 || result.Events[len(result.Events)-1].State != string(state) || result.Metrics.WaitNotifications == 0 {
				t.Fatalf("group wait result = %+v", result)
			}
			if len(result.Jobs) != 1 || result.Jobs[0].ID != job.ID || result.Jobs[0].State != string(state) {
				t.Fatalf("group wait jobs = %+v", result.Jobs)
			}
		})
	}
}

type groupWaitReadyRepository struct {
	delegate_jobs.GroupRepository
	ready chan<- struct{}
}

func (r groupWaitReadyRepository) ListGroup(ctx context.Context, groupID string) ([]project.DelegateJob, error) {
	jobs, err := r.GroupRepository.ListGroup(ctx, groupID)
	select {
	case r.ready <- struct{}{}:
	default:
	}
	return jobs, err
}

func TestWaitForGroupHonoursCancellation(t *testing.T) {
	dbPath, repo, _ := newGroupWaitTestRepo(t, "job-cancel", "group-cancel")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	result, err := waitForGroup(ctx, dbPath, repo, "group-cancel", 0)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait error = %v, want context.DeadlineExceeded", err)
	}
	if result.GroupID != "group-cancel" || result.Cursor == 0 {
		t.Fatalf("partial group result = %+v", result)
	}
}

func TestWaitForGroupReturnsOnWatcherRegistrationFailure(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "missing", "pandorx.db")
	_, err := waitForGroup(context.Background(), dbPath, nil, "group-missing", 0)
	if err == nil || !strings.Contains(err.Error(), "job wait: watch database directory:") {
		t.Fatalf("wait error = %v, want database watcher registration error", err)
	}
}

func TestWaitForGroupReturnsOnWatcherCreationFailure(t *testing.T) {
	newWatcher := newGroupWaitFSWatcher
	newGroupWaitFSWatcher = func() (*fsnotify.Watcher, error) {
		return nil, errors.New("injected watcher creation failure")
	}
	t.Cleanup(func() { newGroupWaitFSWatcher = newWatcher })

	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	_, err := waitForGroup(context.Background(), dbPath, nil, "group-missing", 0)
	if err == nil || !strings.Contains(err.Error(), "job wait: create database watcher: injected watcher creation failure") {
		t.Fatalf("wait error = %v, want database watcher creation error", err)
	}
}

func TestGroupJobsCompleteTreatsCancelledAsTerminal(t *testing.T) {
	jobs := func(states ...project.DelegateJobState) []project.DelegateJob {
		out := make([]project.DelegateJob, 0, len(states))
		for _, state := range states {
			out = append(out, project.DelegateJob{State: string(state)})
		}
		return out
	}
	if !groupJobsComplete(jobs(project.DelegateJobDone, project.DelegateJobCancelled)) {
		t.Fatal("a cancelled job did not count as terminal")
	}
	if groupJobsComplete(jobs(project.DelegateJobDone, project.DelegateJobCancelling)) {
		t.Fatal("a cancelling job counted as terminal")
	}
}

func newGroupWaitTestRepo(t *testing.T, jobID, groupID string) (string, *projectsqlite.DelegateJobRepositorySQLite, *project.DelegateJob) {
	t.Helper()
	workspace := t.TempDir()
	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	job := &project.DelegateJob{
		ID: jobID, GroupID: groupID, Role: "implementer", Provider: "mock", Model: "m", Task: "fixture task",
	}
	if err := repo.Enqueue(context.Background(), job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	return dbPath, repo, job
}
