package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobCancelCommandReportsIdempotentStates(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_DB", workerDBPath(workspace))
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	for _, id := range []string{"running", "paused"} {
		jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: id}))
	}
	_, err = repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	paused, err := repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	lease := delegate_jobs.Lease{JobID: paused.ID, WorkerID: paused.ClaimedBy, Generation: paused.LeaseGeneration, AttemptID: paused.AttemptID}
	jobCancelTestNoError(t, repo.PauseNeedsInput(ctx, lease, "question", "lineage", "step"))
	jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: "queued", Role: "implementer", Task: "queued"}))
	run := func(id string) (string, error) {
		return executeCapability(t, "job", "cancel", id, "--workspace", workspace)
	}
	for _, tc := range []struct{ id, want string }{
		{"queued", "state=cancelled result=cancelled_before_execution"},
		{"queued", "state=cancelled result=already_cancelled"},
		{"running", "state=cancelling result=request_accepted process=termination_pending"},
		{"running", "state=cancelling result=already_requested process=termination_pending"},
		{"paused", "state=cancelled result=cancelled_before_execution"},
		{"paused", "state=cancelled result=already_cancelled"},
	} {
		out, err := run(tc.id)
		if err != nil || !strings.Contains(out, tc.want) {
			t.Fatalf("cancel %s = %q, %v", tc.id, out, err)
		}
	}
	if _, err := run("missing"); err == nil || !strings.Contains(err.Error(), "job not found") {
		t.Fatalf("missing job error = %v", err)
	}
}

func jobCancelTestNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestJobCancelCascadeCommand(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_DB", workerDBPath(workspace))
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	// Pause one child first: Claim is FIFO and it must be the only queued Job.
	jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: "child-b", GroupID: "batch-cli", Role: "implementer", TicketID: "child-b", Task: "b"}))
	paused, err := repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	jobCancelTestNoError(t, repo.PauseNeedsInput(ctx, delegate_jobs.Lease{JobID: paused.ID, WorkerID: paused.ClaimedBy, Generation: paused.LeaseGeneration, AttemptID: paused.AttemptID}, "question", "lineage", "step"))
	for _, id := range []string{"child-a", "root"} {
		group := ""
		if id == "child-a" {
			group = "batch-cli"
		}
		jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: id, GroupID: group, Role: "implementer", TicketID: id, Task: id}))
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO delegation_child_decisions(batch_id, parent_job_id, parent_step_id, decision, decided_at)
		VALUES ('batch-cli', 'root', 'step', 'approve', ?)`, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) (string, error) {
		return executeCapability(t, append([]string{"job", "cancel"}, append(args, "--workspace", workspace)...)...)
	}
	out, err := run("root", "--cascade", "--reason", "ops window")
	if err != nil {
		t.Fatalf("cascade cancel: %v\n%s", err, out)
	}
	for _, want := range []string{
		"job=root cascade members=3 changed=3",
		`job=root depth=0 state=cancelled result=cancelled reason="human_requested: ops window"`,
		`job=child-a depth=1 state=cancelled result=cancelled reason="human_requested: ops window"`,
		`job=child-b depth=1 state=cancelled result=cancelled reason="human_requested: ops window"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("cascade output = %q, want %q", out, want)
		}
	}
	out, err = run("root", "--cascade")
	if err != nil || !strings.Contains(out, "changed=0") || !strings.Contains(out, "result=already_cancelled") {
		t.Fatalf("repeated cascade = %q, %v", out, err)
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--cascade", "--group", "batch-cli"}, "cannot be combined with --group"},
		{[]string{"root", "--cascade", "--force-indeterminate"}, "cannot be combined with --force-indeterminate"},
	} {
		if _, err := executeCapability(t, append([]string{"job", "cancel"}, append(tc.args, "--workspace", workspace)...)...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v = %v, want %q", tc.args, err, tc.want)
		}
	}
	t.Setenv(run_flow.DelegatedRoleEnv, "implementer")
	if _, err := run("root", "--cascade"); err == nil || !strings.Contains(err.Error(), "delegated role") {
		t.Fatalf("delegated cascade cancel = %v, want the job children guard", err)
	}
}

func TestJobCancelForceIndeterminate(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_DB", workerDBPath(workspace))
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	for _, id := range []string{"stuck", "running"} {
		jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: id}))
	}
	stuck, err := repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	_, err = repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	_, err = repo.RequestCancellation(ctx, stuck.ID, "")
	jobCancelTestNoError(t, err)
	run := func(args ...string) (string, error) {
		return executeCapability(t, append([]string{"job", "cancel"}, append(args, "--workspace", workspace)...)...)
	}

	// A fresh request for a running job is graceful even with the force flag.
	out, err := run("running", "--force-indeterminate")
	if err != nil || !strings.Contains(out, "state=cancelling") || !strings.Contains(out, "request_accepted") {
		t.Fatalf("running forced cancel = %q, %v", out, err)
	}
	// Without force a stuck job stays pending and points at the manual escape.
	out, err = run(stuck.ID)
	if err != nil || !strings.Contains(out, "already_requested") || !strings.Contains(out, "--force-indeterminate") {
		t.Fatalf("pending cancel = %q, %v", out, err)
	}
	// Force closes the unconfirmed stop as indeterminate, not cancelled, once.
	for _, want := range []string{"state=failed result=cancellation_indeterminate", "already_cancellation_indeterminate"} {
		out, err = run(stuck.ID, "--force-indeterminate")
		if err != nil || !strings.Contains(out, want) {
			t.Fatalf("forced cancel = %q, want %q, %v", out, want, err)
		}
	}
}

func TestJobCancelReasonIsSanitizedAndStored(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_DB", workerDBPath(workspace))
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: "reason", Role: "implementer", Task: "task"}))
	out, err := executeCapability(t, "job", "cancel", "reason", "--reason", "  deploy\x00 freeze token=abc123  ", "--workspace", workspace)
	if err != nil {
		t.Fatalf("cancel with reason: %v (%s)", err, out)
	}
	stored, err := repo.Get(ctx, "reason")
	want := "human_requested: deploy freeze token=[REDACTED]"
	if err != nil || stored.CancelReason != want {
		t.Fatalf("stored reason = %+v, %v; want %q", stored, err, want)
	}
	if !strings.Contains(out, `reason="`+want+`"`) {
		t.Fatalf("cancel output does not report the reason: %s", out)
	}
}

func TestJobCancelGroupCommand(t *testing.T) {
	workspace := t.TempDir()
	t.Setenv("PANDORX_DB", workerDBPath(workspace))
	db, err := platsqlite.Open(workerDBPath(workspace), platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	for _, id := range []string{"member-a", "member-b"} {
		jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: id, GroupID: "group-cli", Role: "implementer", Task: id}))
	}
	jobCancelTestNoError(t, repo.Enqueue(ctx, &project.DelegateJob{ID: "outside", Role: "implementer", Task: "outside"}))
	claimed, err := repo.Claim(ctx, "worker", time.Minute)
	jobCancelTestNoError(t, err)
	jobCancelTestNoError(t, repo.PauseNeedsInput(ctx, delegate_jobs.Lease{JobID: claimed.ID, WorkerID: claimed.ClaimedBy, Generation: claimed.LeaseGeneration, AttemptID: claimed.AttemptID}, "question", "lineage", "step"))

	run := func(args ...string) (string, error) {
		return executeCapability(t, append([]string{"job", "cancel"}, append(args, "--workspace", workspace)...)...)
	}
	out, err := run("--group", "group-cli", "--reason", "ops window")
	if err != nil {
		t.Fatalf("group cancel: %v\n%s", err, out)
	}
	for _, want := range []string{
		"group=group-cli members=2 changed=2",
		`job=member-a state=cancelled result=cancelled reason="human_requested: ops window"`,
		`job=member-b state=cancelled result=cancelled reason="human_requested: ops window"`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("group cancel output = %q, want %q", out, want)
		}
	}
	if stored, err := repo.Get(ctx, "outside"); err != nil || stored.State != string(project.DelegateJobQueued) {
		t.Fatalf("job outside the group = %+v, %v", stored, err)
	}
	out, err = run("--group", "group-cli")
	if err != nil || !strings.Contains(out, "changed=0") || !strings.Contains(out, "result=already_cancelled") {
		t.Fatalf("repeated group cancel = %q, %v", out, err)
	}

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"--workspace", workspace}, "exactly one"},
		{[]string{"member-b", "--group", "group-cli", "--workspace", workspace}, "exactly one"},
		{[]string{"--group", "group-cli", "--force-indeterminate", "--workspace", workspace}, "cannot be combined"},
		{[]string{"--group", "missing-group", "--workspace", workspace}, "not found"},
	} {
		if _, err := executeCapability(t, append([]string{"job", "cancel"}, tc.args...)...); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v = %v, want %q", tc.args, err, tc.want)
		}
	}

	t.Setenv(run_flow.DelegatedRoleEnv, "implementer")
	if _, err := run("--group", "group-cli"); err == nil || !strings.Contains(err.Error(), "delegated role") {
		t.Fatalf("delegated group cancel = %v, want the job children guard", err)
	}
}
