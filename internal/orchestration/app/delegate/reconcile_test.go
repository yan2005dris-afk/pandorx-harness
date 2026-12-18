package delegate

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

type runWorkspace struct {
	runs delegate_jobs.RunRepository
	jobs *projectsqlite.DelegateJobRepositorySQLite
	raw  *sql.DB
}

// openRunWorkspace opens one independent connection to a workspace database.
func openRunWorkspace(t *testing.T, path string) runWorkspace {
	t.Helper()
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return runWorkspace{
		runs: projectsqlite.NewExecutionRunRepositorySQLite(db.DB),
		jobs: projectsqlite.NewDelegateJobRepositorySQLite(db.DB),
		raw:  db.DB,
	}
}

func newAuthorizedRun(t *testing.T, runs delegate_jobs.RunRepository, key string) project.ExecutionRun {
	t.Helper()
	run := project.ExecutionRun{
		Task: project.FrozenTask{
			Slug: "task-a", Representation: project.TaskRepresentationMarkdown,
			Revision: 3, Status: "progress", PlanHash: "sha256:plan-a",
		},
		Authorization: project.Authorization{
			Basis: project.AuthorizationBasisApproval, ApprovalID: "ap_1",
			Scope: "project", Source: "policy", Reason: "allowed",
		},
		IdempotencyKey: key,
	}
	stored, _, err := runs.Create(t.Context(), &run)
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	return stored
}

func enqueueJobForRun(t *testing.T, jobs delegate_jobs.JobRepository, runID string) *project.DelegateJob {
	t.Helper()
	job := &project.DelegateJob{
		ID: "job-" + runID, Role: "implementer", Provider: "mock", Model: "m",
		Task: "do it", TicketID: "task-a", IdempotencyKey: "run:" + runID,
	}
	if err := jobs.Enqueue(t.Context(), job); err != nil {
		t.Fatalf("enqueue job: %v", err)
	}
	return job
}

func reconcileService(stores runWorkspace) *Service {
	return NewService(Config{Runs: stores.runs, Jobs: stores.jobs})
}

// TestReconcileRecoversCrashPoints stops after each write of the dispatch sequence.
func TestReconcileRecoversCrashPoints(t *testing.T) {
	t.Run("after run before job", func(t *testing.T) {
		stores := openRunWorkspace(t, filepath.Join(t.TempDir(), "ws.db"))
		svc := reconcileService(stores)
		run := newAuthorizedRun(t, stores.runs, "key-1")

		got, err := svc.Reconcile(t.Context(), run.ID)
		if err != nil || !got.PendingDispatch || got.Run.State != project.RunStateAuthorized || got.Run.Generation != 0 {
			t.Fatalf("before job = %+v err=%v, want pending authorized", got, err)
		}
		// The retry dispatches: the Job appears under the key derived from the run.
		enqueueJobForRun(t, stores.jobs, run.ID)
		got, err = svc.Reconcile(t.Context(), run.ID)
		if err != nil || got.Run.State != project.RunStateDispatched || got.Run.References.JobID == "" || !got.Changed {
			t.Fatalf("after job = %+v err=%v, want dispatched", got, err)
		}
	})

	t.Run("after job before attach", func(t *testing.T) {
		stores := openRunWorkspace(t, filepath.Join(t.TempDir(), "ws.db"))
		svc := reconcileService(stores)
		run := newAuthorizedRun(t, stores.runs, "key-1")
		job := enqueueJobForRun(t, stores.jobs, run.ID)

		got, err := svc.Reconcile(t.Context(), run.ID)
		if err != nil || got.Run.State != project.RunStateDispatched || got.Run.References.JobID != job.ID {
			t.Fatalf("reconcile = %+v err=%v, want job %s bound", got, err, job.ID)
		}
		again, err := svc.Reconcile(t.Context(), run.ID)
		if err != nil || again.Changed || again.Run.Generation != got.Run.Generation {
			t.Fatalf("replay = %+v err=%v, want unchanged", again, err)
		}
	})

	t.Run("after attach before dispatch", func(t *testing.T) {
		stores := openRunWorkspace(t, filepath.Join(t.TempDir(), "ws.db"))
		svc := reconcileService(stores)
		run := newAuthorizedRun(t, stores.runs, "key-1")
		job := enqueueJobForRun(t, stores.jobs, run.ID)
		if _, err := stores.runs.AttachJob(t.Context(), run.ID, job.ID, 0); err != nil {
			t.Fatalf("attach: %v", err)
		}

		got, err := svc.Reconcile(t.Context(), run.ID)
		if err != nil || got.PendingDispatch || got.Changed || got.Run.State != project.RunStateDispatched || got.Run.Generation != 1 {
			t.Fatalf("reconcile = %+v err=%v, want unchanged dispatched", got, err)
		}
		listed, err := stores.jobs.List(t.Context())
		if err != nil || len(listed) != 1 {
			t.Fatalf("jobs = %d err=%v, want exactly the dispatched one", len(listed), err)
		}
	})
}

// TestReconcileProjectsClaimAndLostAttempt links a claim and marks a lost one indeterminate.
func TestReconcileProjectsClaimAndLostAttempt(t *testing.T) {
	stores := openRunWorkspace(t, filepath.Join(t.TempDir(), "ws.db"))
	svc := reconcileService(stores)
	run := newAuthorizedRun(t, stores.runs, "key-1")
	job := enqueueJobForRun(t, stores.jobs, run.ID)
	if _, err := svc.Reconcile(t.Context(), run.ID); err != nil {
		t.Fatalf("bind: %v", err)
	}
	claimed, err := stores.jobs.Claim(t.Context(), "worker-1", time.Minute)
	if err != nil || claimed == nil || claimed.ID != job.ID {
		t.Fatalf("claim = %+v err=%v, want %s", claimed, err, job.ID)
	}

	got, err := svc.Reconcile(t.Context(), run.ID)
	if err != nil || got.Run.State != project.RunStateRunning || got.Run.References.AttemptID == "" {
		t.Fatalf("claimed = %+v err=%v, want running with an attempt", got, err)
	}

	// The worker died: the lease is no longer owned, so the outcome is unknown.
	if _, err := stores.raw.ExecContext(t.Context(),
		`UPDATE delegation_jobs SET lease_expires_at = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC(), job.ID); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	got, err = svc.Reconcile(t.Context(), run.ID)
	if err != nil || got.Run.State != project.RunStateIndeterminate {
		t.Fatalf("lost attempt = %+v err=%v, want indeterminate", got, err)
	}
	again, err := svc.Reconcile(t.Context(), run.ID)
	if err != nil || again.Changed || again.Run.State != project.RunStateIndeterminate {
		t.Fatalf("terminal replay = %+v err=%v, want unchanged indeterminate", again, err)
	}
}

// TestReconcileClosesFromDurableJobState projects a Job row left by a crashed worker.
func TestReconcileClosesFromDurableJobState(t *testing.T) {
	tests := []struct {
		name       string
		state      string
		resultCode string
		want       project.RunState
	}{
		{"done", "done", "", project.RunStateSucceeded},
		{"failed", "failed", "provider_error", project.RunStateFailed},
		{"indeterminate", "failed", "lease_expired_indeterminate", project.RunStateIndeterminate},
		{"cancelled", "cancelled", "", project.RunStateCancelled},
		{"expired", "expired", "", project.RunStateExpired},
		{"needs input", "needs_input", "", project.RunStatePaused},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			stores := openRunWorkspace(t, filepath.Join(t.TempDir(), "ws.db"))
			svc := reconcileService(stores)
			run := newAuthorizedRun(t, stores.runs, "key-1")
			job := enqueueJobForRun(t, stores.jobs, run.ID)
			if _, err := svc.Reconcile(t.Context(), run.ID); err != nil {
				t.Fatalf("bind: %v", err)
			}
			if _, err := stores.raw.ExecContext(t.Context(), `UPDATE delegation_jobs
				SET state = ?, result_code = ?, lineage_id = ?, step_id = ?, finished_at = ? WHERE id = ?`,
				test.state, test.resultCode, "lin-1", "step-1", time.Now().UTC(), job.ID); err != nil {
				t.Fatalf("write job state: %v", err)
			}
			got, err := svc.Reconcile(t.Context(), run.ID)
			if err != nil || got.Run.State != test.want {
				t.Fatalf("reconcile = %+v err=%v, want %s", got, err, test.want)
			}
			if test.want == project.RunStateSucceeded && (got.Run.References.LineageID != "lin-1" || got.Run.References.StepID != "step-1") {
				t.Fatalf("succeeded run lost its lineage references: %+v", got.Run.References)
			}
		})
	}
}

// TestReconcileBoundJobVanished treats a vanished Job as indeterminate, not success.
func TestReconcileBoundJobVanished(t *testing.T) {
	stores := openRunWorkspace(t, filepath.Join(t.TempDir(), "ws.db"))
	svc := reconcileService(stores)
	run := newAuthorizedRun(t, stores.runs, "key-1")
	job := enqueueJobForRun(t, stores.jobs, run.ID)
	if _, err := svc.Reconcile(t.Context(), run.ID); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if _, err := stores.raw.ExecContext(t.Context(), `DELETE FROM delegation_jobs WHERE id = ?`, job.ID); err != nil {
		t.Fatalf("delete job: %v", err)
	}
	got, err := svc.Reconcile(t.Context(), run.ID)
	if err != nil || got.Run.State != project.RunStateIndeterminate {
		t.Fatalf("vanished job = %+v err=%v, want indeterminate", got, err)
	}
}

// TestReconcileTwoConnectionsObserveOnce races two connections on one observation.
func TestReconcileTwoConnectionsObserveOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ws.db")
	first := openRunWorkspace(t, path)
	second := openRunWorkspace(t, path)
	run := newAuthorizedRun(t, first.runs, "key-1")
	enqueueJobForRun(t, first.jobs, run.ID)
	if _, err := reconcileService(first).Reconcile(t.Context(), run.ID); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if _, err := first.jobs.Claim(t.Context(), "worker-1", time.Minute); err != nil {
		t.Fatalf("claim: %v", err)
	}

	start := make(chan struct{})
	results := make(chan RunReconciliation, 2)
	for _, stores := range []runWorkspace{first, second} {
		go func(svc *Service) {
			<-start
			got, err := svc.Reconcile(context.Background(), run.ID)
			if err != nil {
				t.Errorf("concurrent reconcile: %v", err)
			}
			results <- got
		}(reconcileService(stores))
	}
	close(start)
	changed := 0
	for i := 0; i < 2; i++ {
		got := <-results
		if got.Changed {
			changed++
		}
		if got.Run.State != project.RunStateRunning {
			t.Fatalf("observed %s, want running", got.Run.State)
		}
	}
	if changed != 1 {
		t.Fatalf("%d reconcilers applied the observation, want exactly 1", changed)
	}
	if final, err := first.runs.Get(t.Context(), run.ID); err != nil || final.State != project.RunStateRunning || final.Generation != 2 {
		t.Fatalf("final = %+v err=%v, want running at generation 2", final, err)
	}
}

// TestExecutionRunIDForJobNamesUnboundRun keeps an unbound run reachable by its Job key.
func TestExecutionRunIDForJobNamesUnboundRun(t *testing.T) {
	stores := openRunWorkspace(t, filepath.Join(t.TempDir(), "ws.db"))
	run := newAuthorizedRun(t, stores.runs, "key-1")
	job := enqueueJobForRun(t, stores.jobs, run.ID)
	if got := ExecutionRunIDForJob(t.Context(), stores.runs, job); got != run.ID {
		t.Fatalf("unbound run = %q, want %q", got, run.ID)
	}
	other := &project.DelegateJob{ID: "job-other", IdempotencyKey: "run:" + run.ID}
	if _, err := stores.runs.AttachJob(t.Context(), run.ID, job.ID, 0); err != nil {
		t.Fatalf("attach: %v", err)
	}
	if got := ExecutionRunIDForJob(t.Context(), stores.runs, other); got != "" {
		t.Fatalf("run bound to %s was returned for %s", job.ID, other.ID)
	}
}
