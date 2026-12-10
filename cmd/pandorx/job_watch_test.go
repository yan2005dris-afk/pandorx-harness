package main

import (
	"bytes"
	"context"
	"encoding/json"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobWatchCmdDoneExitsZero(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(workspace)

	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	_ = os.MkdirAll(filepath.Dir(dbPath), 0o755)
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	jobSvc := delegate_jobs.NewService(repo)

	jobID := "job-watch-done-1"
	job := &project.DelegateJob{
		ID:       jobID,
		Role:     "implementer",
		Provider: "mock",
		Model:    "m",
		Task:     "do work",
	}
	if err := jobSvc.Enqueue(context.Background(), job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(context.Background(), "test-worker", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	cmd := newJobWatchCmd()
	var outBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetArgs([]string{jobID})

	// Run in background and complete
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- cmd.Execute()
	}()

	time.Sleep(50 * time.Millisecond)
	_ = delegate_jobs.AppendJobLog(jobID, "streaming activity line 1")
	time.Sleep(50 * time.Millisecond)
	_ = delegate_jobs.AppendJobLog(jobID, "streaming activity line 2")
	time.Sleep(50 * time.Millisecond)

	if err := jobSvc.Complete(context.Background(), leaseOf(claimed), "lin-done-123", "step-1", "all good", time.Now().UTC()); err != nil {
		t.Fatalf("complete: %v", err)
	}

	select {
	case err := <-doneCh:
		if err != nil {
			t.Fatalf("job watch returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("job watch did not finish")
	}

	output := outBuf.String()
	if !strings.Contains(output, "streaming activity line 1") {
		t.Errorf("output missing stream line 1: %q", output)
	}
	if !strings.Contains(output, "streaming activity line 2") {
		t.Errorf("output missing stream line 2: %q", output)
	}
	if !strings.Contains(output, "job="+jobID+" state=done lineage=lin-done-123") {
		t.Errorf("output missing terminal summary line: %q", output)
	}
}

func TestJobWatchCmdFailedExitsNonZero(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(workspace)

	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	_ = os.MkdirAll(filepath.Dir(dbPath), 0o755)
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	jobSvc := delegate_jobs.NewService(repo)

	jobID := "job-watch-fail-1"
	job := &project.DelegateJob{
		ID:       jobID,
		Role:     "implementer",
		Provider: "mock",
		Model:    "m",
		Task:     "do work",
	}
	if err := jobSvc.Enqueue(context.Background(), job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(context.Background(), "test-worker", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}

	cmd := newJobWatchCmd()
	var outBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetArgs([]string{jobID})

	doneCh := make(chan error, 1)
	go func() {
		doneCh <- cmd.Execute()
	}()

	time.Sleep(50 * time.Millisecond)
	_ = delegate_jobs.AppendJobLog(jobID, "error encountered")
	time.Sleep(50 * time.Millisecond)

	if err := jobSvc.Fail(context.Background(), leaseOf(claimed), "quota exceeded", time.Now().UTC()); err != nil {
		t.Fatalf("fail: %v", err)
	}

	select {
	case err := <-doneCh:
		if err == nil {
			t.Fatal("expected error on failed job, got nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("job watch did not finish")
	}

	output := outBuf.String()
	if !strings.Contains(output, "job="+jobID+" state=failed") {
		t.Errorf("output missing failed summary line: %q", output)
	}
}

func TestJobWatchCmdNotFound(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(workspace)

	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	_ = os.MkdirAll(filepath.Dir(dbPath), 0o755)
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	cmd := newJobWatchCmd()
	cmd.SetArgs([]string{"job-does-not-exist"})
	err = cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestJobWatchCmdAlreadyTerminalExitsImmediately(t *testing.T) {
	workspace := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(workspace)

	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	_ = os.MkdirAll(filepath.Dir(dbPath), 0o755)
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	jobSvc := delegate_jobs.NewService(repo)

	jobID := "job-watch-already-done"
	job := &project.DelegateJob{
		ID:        jobID,
		Role:      "implementer",
		Provider:  "mock",
		Model:     "m",
		Task:      "do work",
		LineageID: "lin-early",
	}
	if err := jobSvc.Enqueue(context.Background(), job); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	claimed, err := jobSvc.Claim(context.Background(), "test-worker", time.Minute)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if err := jobSvc.Complete(context.Background(), leaseOf(claimed), "lin-early", "step-early", "", time.Now().UTC()); err != nil {
		t.Fatalf("complete: %v", err)
	}
	_ = delegate_jobs.AppendJobLog(jobID, "past output line")

	cmd := newJobWatchCmd()
	var outBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetArgs([]string{jobID})

	start := time.Now()
	err = cmd.Execute()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("expected immediate return, took %s", time.Since(start))
	}

	output := outBuf.String()
	if !strings.Contains(output, "past output line") {
		t.Errorf("output missing past log line: %q", output)
	}
	if !strings.Contains(output, "job="+jobID+" state=done lineage=lin-early") {
		t.Errorf("output missing summary: %q", output)
	}
}

func TestWatchQuestionRequiresExplicitConfirmation(t *testing.T) {
	q := sdomain.InputQuestion{Question: "Choose", Options: []sdomain.QuestionOption{{Label: "A,B", Recommended: true}, {Label: "C"}}, MultiSelect: true}
	for _, tc := range []struct {
		input, want string
		invalid     bool
	}{
		{"1 2\ny\n", `["A,B","C"]`, false}, {"1\nn\n", "", false}, {"1 1\ny\n", "", true}, {"3\ny\n", "", true}, {"", "", false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			var out bytes.Buffer
			got, err := promptJobAnswer(strings.NewReader(tc.input), &out, q)
			if got != tc.want || (err != nil) != tc.invalid {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}
func TestWatchQuestionWithoutTerminal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	path := filepath.Join(".pandorx", "pandorx.db")
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	jobs := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	job := &project.DelegateJob{ID: "paused", Role: "implementer", Task: "choose"}
	if err := jobs.Enqueue(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	claimed, err := jobs.Claim(t.Context(), "test-worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := jobs.PauseNeedsInput(t.Context(), leaseOf(claimed), `PANDORX_NEEDS_INPUT {"question":"Choose","options":[{"label":"A"}]}`, "lin", "step"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"paused"}, {"paused", "--json"}} {
		cmd := newJobWatchCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		var q sdomain.InputQuestion
		if err := json.Unmarshal(out.Bytes(), &q); err != nil || q.Question != "Choose" || len(q.Options) != 1 {
			t.Fatalf("bad question: %s, %v", out.String(), err)
		}
	}
}

func TestJobWaitJSONUsesStableResultContract(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PANDORX_WORKSPACE", t.TempDir())
	t.Chdir(t.TempDir())

	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	for _, tc := range []struct{ state, want string }{
		{"done", "done"}, {"needs_input", "needs_input"},
		{"awaiting_review_approval", "awaiting_review_approval"}, {"running", "failed"},
	} {
		t.Run(tc.state, func(t *testing.T) {
			job := &project.DelegateJob{
				ID: tc.state, Role: "implementer", Provider: "mock", Model: "m",
				Task:   "return the structured result",
				Output: "completed", LineageID: "lin-1", StepID: "step-1",
			}
			if err := repo.Enqueue(t.Context(), job); err != nil {
				t.Fatal(err)
			}
			claimed, err := repo.Claim(t.Context(), "test-worker", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			switch tc.state {
			case string(project.DelegateJobDone):
				err = repo.Complete(t.Context(), leaseOf(claimed), job.LineageID, job.StepID, job.Output, time.Now().UTC())
			case string(project.DelegateJobNeedsInput):
				err = repo.PauseNeedsInput(t.Context(), leaseOf(claimed), "Which option?", job.LineageID, job.StepID)
			case string(project.DelegateJobAwaitingReviewApproval):
				err = repo.PauseAwaitingReview(t.Context(), leaseOf(claimed), job.LineageID, job.StepID, job.Output)
			case string(project.DelegateJobRunning):
				_, err = db.DB.ExecContext(t.Context(), `UPDATE delegation_jobs SET lease_expires_at = ? WHERE id = ?`, time.Now().UTC().Add(-time.Minute), job.ID)
			}
			if err != nil {
				t.Fatalf("set up %s job: %v", tc.state, err)
			}

			cmd := newJobWaitCmd()
			var out bytes.Buffer
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true
			cmd.SetOut(&out)
			cmd.SetArgs([]string{job.ID, "--workspace", workspace, "--json", "--timeout", "200ms"})
			if err := cmd.Execute(); (err != nil) != (tc.want == "failed") {
				t.Fatalf("wait: %v\n%s", err, out.String())
			}
			var got map[string]any
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatalf("wait output is not JSON: %v\n%s", err, out.String())
			}
			for key, want := range map[string]string{
				"job_id": job.ID, "state": tc.want, "task": job.Task, "role": job.Role,
				"provider": job.Provider, "model": job.Model, "output": job.Output,
				"lineage_id": job.LineageID, "step_id": job.StepID,
			} {
				if got[key] != want {
					t.Errorf("JSON %s = %v, want %q; payload=%v", key, got[key], want, got)
				}
			}
		})
	}
}

func TestJobStatusJSONUsesExplicitWorkspace(t *testing.T) {
	workspace := t.TempDir()
	otherWorkspace := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PANDORX_WORKSPACE", otherWorkspace)
	t.Setenv("PANDORX_DB", "")
	t.Chdir(otherWorkspace)

	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	job := &project.DelegateJob{
		ID: "job-status-json", Role: "reviewer", Provider: "mock", Model: "m",
		Task:   "inspect the result",
		Output: "reviewed", LineageID: "lin-2", StepID: "step-2",
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	if err := repo.Enqueue(t.Context(), job); err != nil {
		db.Close()
		t.Fatal(err)
	}
	claimed, err := repo.Claim(t.Context(), "test-worker", time.Minute)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := repo.Complete(t.Context(), leaseOf(claimed), job.LineageID, job.StepID, job.Output, time.Now().UTC()); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	out, err := executeCapability(t, "job", "status", "job", job.ID, "--workspace", workspace, "--json")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("status output is not JSON: %v\n%s", err, out)
	}
	if got["job_id"] != job.ID || got["status"] != "done" || got["role"] != job.Role || got["lineage_id"] != job.LineageID {
		t.Fatalf("status output does not match the stored job: %v", got)
	}
}

func TestJobWaitJSONReturnsFailedResultAndError(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	dbPath := filepath.Join(workspace, ".pandorx", "pandorx.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	job := &project.DelegateJob{ID: "job-wait-failed-json"}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	if err := repo.Enqueue(t.Context(), job); err != nil {
		db.Close()
		t.Fatal(err)
	}
	claimed, err := repo.Claim(t.Context(), "test-worker", time.Minute)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	jobs := delegate_jobs.NewService(repo)
	if err := jobs.FailProvider(t.Context(), leaseOf(claimed), "lin-failed", "provider_auth_failed", "provider failed", time.Now().UTC()); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := newJobWaitCmd()
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{job.ID, "--workspace", workspace, "--json"})
	err = cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "finished with state failed") {
		t.Fatalf("expected a non-zero failure result, got %v; output=%s", err, out.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("failed wait output is not JSON: %v\n%s", err, out.String())
	}
	if got["state"] != "failed" || got["error"] != "provider failed" || got["result_code"] != "provider_auth_failed" {
		t.Fatalf("failed wait output lost terminal failure details: %v", got)
	}
}
