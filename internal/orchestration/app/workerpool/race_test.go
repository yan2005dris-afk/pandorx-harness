package workerpool

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// raceWorker is the two-connection race fixture: connection A is the worker's
// mutator behind the single JobWriter and connection B is an independent
// process-like writer on the same SQLite file.
type raceWorker struct {
	ctx   context.Context
	repoA *projectsqlite.DelegateJobRepositorySQLite
	repoB *projectsqlite.DelegateJobRepositorySQLite
	svcA  *delegate_jobs.Service
	svcB  *delegate_jobs.Service
}

func newRaceWorker(t *testing.T) *raceWorker {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "worker-race.db")
	dbA, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open first worker connection: %v", err)
	}
	t.Cleanup(func() { _ = dbA.Close() })
	dbB, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open second worker connection: %v", err)
	}
	t.Cleanup(func() { _ = dbB.Close() })
	repoA := projectsqlite.NewDelegateJobRepositorySQLite(dbA.DB)
	repoB := projectsqlite.NewDelegateJobRepositorySQLite(dbB.DB)
	return &raceWorker{
		ctx: ctx, repoA: repoA, repoB: repoB,
		svcA: delegate_jobs.NewService(repoA), svcB: delegate_jobs.NewService(repoB),
	}
}

// claim enqueues and claims one Job on connection A.
func (f *raceWorker) claim(t *testing.T, id string) (*project.DelegateJob, delegate_jobs.Lease) {
	t.Helper()
	if err := f.svcA.Enqueue(f.ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: id, State: string(project.DelegateJobQueued)}); err != nil {
		t.Fatalf("enqueue %s: %v", id, err)
	}
	job, err := f.svcA.Claim(f.ctx, "worker-a", time.Minute)
	if err != nil {
		t.Fatalf("claim %s: %v", id, err)
	}
	return job, delegate_jobs.Lease{JobID: job.ID, WorkerID: job.ClaimedBy, Generation: job.LeaseGeneration, AttemptID: job.AttemptID}
}

func (f *raceWorker) newWriter(t *testing.T, concurrency int) *JobWriter {
	t.Helper()
	writer := NewJobWriter(f.svcA, concurrency)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := writer.Close(ctx); err != nil {
			t.Errorf("close writer: %v", err)
		}
	})
	return writer
}

func submitRaceOp(writer *JobWriter, lease delegate_jobs.Lease, kind WriteKind, run func(JobStateMutator) error) error {
	return writer.Submit(context.Background(), WriteOp{JobID: lease.JobID, Generation: lease.Generation, Kind: kind, Run: run})
}

func waitRaceSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

// TestJobWriterHeartbeatTerminalRaceAcrossConnections holds a worker heartbeat
// inside the writer while an independent connection terminalizes the same Job.
// The heartbeat and the late terminal must both observe the lost lease: the
// writer never publishes a second terminal.
func TestJobWriterHeartbeatTerminalRaceAcrossConnections(t *testing.T) {
	f := newRaceWorker(t)
	job, lease := f.claim(t, "race-heartbeat-terminal")
	writer := f.newWriter(t, 2)

	heartbeatEntered := make(chan struct{})
	releaseHeartbeat := make(chan struct{})
	heartbeatDone := make(chan error, 1)
	go func() {
		heartbeatDone <- submitRaceOp(writer, lease, WriteHeartbeat, func(m JobStateMutator) error {
			close(heartbeatEntered)
			<-releaseHeartbeat
			return m.Heartbeat(f.ctx, lease, time.Now().UTC().Add(time.Minute))
		})
	}()
	waitRaceSignal(t, heartbeatEntered, "heartbeat inside the writer")

	// The other connection wins the terminal while the heartbeat waits.
	if err := f.svcB.Complete(f.ctx, lease, "lineage-b", "step-b", "done by B", time.Now().UTC()); err != nil {
		t.Fatalf("second connection complete: %v", err)
	}
	close(releaseHeartbeat)
	if err := <-heartbeatDone; !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("heartbeat after terminal = %v, want ErrLeaseLost", err)
	}

	lateTerminalRan := false
	err := submitRaceOp(writer, lease, WriteTerminal, func(m JobStateMutator) error {
		lateTerminalRan = true
		return m.Fail(f.ctx, lease, "late failure", time.Now().UTC())
	})
	if !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("late terminal = %v, want ErrLeaseLost", err)
	}
	if !lateTerminalRan {
		t.Fatal("late terminal did not reach the SQL predicate that rejected it")
	}

	stored, err := f.svcB.Get(f.ctx, job.ID)
	if err != nil {
		t.Fatalf("get terminal job: %v", err)
	}
	if stored.State != string(project.DelegateJobDone) || stored.Output != "done by B" {
		t.Fatalf("stored job = %+v, want the single done terminal from B", stored)
	}
	attempts, err := f.repoB.ListAttempts(f.ctx, job.ID)
	if err != nil {
		t.Fatalf("list attempts: %v", err)
	}
	if len(attempts) != 1 || attempts[0].State != project.DelegateAttemptSucceeded {
		t.Fatalf("attempt history = %+v, want one completed attempt", attempts)
	}
}

// TestJobWriterCancellationOutranksTimeoutAcrossConnections requests a human
// cancellation on the second connection, then submits a timeout: the writer
// must refuse the timeout without running it and confirm the cancellation.
func TestJobWriterCancellationOutranksTimeoutAcrossConnections(t *testing.T) {
	f := newRaceWorker(t)
	job, lease := f.claim(t, "race-cancel-timeout")
	writer := f.newWriter(t, 2)

	if _, err := f.svcB.RequestCancellation(f.ctx, job.ID, "race test"); err != nil {
		t.Fatalf("request cancellation: %v", err)
	}
	if err := submitRaceOp(writer, lease, WriteHeartbeat, func(m JobStateMutator) error {
		return m.Heartbeat(f.ctx, lease, time.Now().UTC().Add(time.Minute))
	}); !errors.Is(err, delegate_jobs.ErrCancellationRequested) {
		t.Fatalf("heartbeat of a cancelling job = %v, want ErrCancellationRequested", err)
	}
	if !writer.CancellationRequested(job.ID, lease.Generation) {
		t.Fatal("writer did not latch the observed cancellation")
	}

	timeoutRan := false
	if err := submitRaceOp(writer, lease, WriteTimeout, func(m JobStateMutator) error {
		timeoutRan = true
		return m.FailExecutionTimeout(f.ctx, lease, "", "", "", delegate_jobs.ExecutionTimeoutResultCode, "timeout", "", time.Now().UTC())
	}); !errors.Is(err, delegate_jobs.ErrCancellationRequested) {
		t.Fatalf("timeout after cancellation = %v, want ErrCancellationRequested", err)
	}
	if timeoutRan {
		t.Fatal("timeout reached the database after a cancellation was observed")
	}

	if err := submitRaceOp(writer, lease, WriteCancellation, func(m JobStateMutator) error {
		return m.ConfirmCancellation(f.ctx, lease, "lineage", "step", "partial", time.Now().UTC())
	}); err != nil {
		t.Fatalf("confirm cancellation: %v", err)
	}
	stored, err := f.svcB.Get(f.ctx, job.ID)
	if err != nil {
		t.Fatalf("get cancelled job: %v", err)
	}
	if stored.State != string(project.DelegateJobCancelled) || stored.ResultCode != "cancelled" {
		t.Fatalf("stored job = %+v, want cancelled/cancelled", stored)
	}
}

// TestJobWriterTimeoutDoesNotPublishAfterLeaseLoss expires the lease on the
// second connection, lets that connection finalize the Job as indeterminate,
// and proves the worker timeout neither changes the terminal state nor revives
// the lost lease.
func TestJobWriterTimeoutDoesNotPublishAfterLeaseLoss(t *testing.T) {
	f := newRaceWorker(t)
	job, lease := f.claim(t, "race-timeout-lease-loss")
	writer := f.newWriter(t, 2)

	if err := f.repoB.Heartbeat(f.ctx, lease, time.Now().UTC().Add(-time.Hour)); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	if _, err := f.svcB.Claim(f.ctx, "worker-b", time.Minute); !errors.Is(err, delegate_jobs.ErrNoQueuedJob) {
		t.Fatalf("claim after expired lease = %v, want ErrNoQueuedJob", err)
	}

	timeoutRan := false
	err := submitRaceOp(writer, lease, WriteTimeout, func(m JobStateMutator) error {
		timeoutRan = true
		return m.FailExecutionTimeout(f.ctx, lease, "", "", "", delegate_jobs.ExecutionTimeoutResultCode, "timeout", "", time.Now().UTC())
	})
	if !errors.Is(err, delegate_jobs.ErrLeaseLost) {
		t.Fatalf("timeout after lease loss = %v, want ErrLeaseLost", err)
	}
	if !timeoutRan {
		t.Fatal("timeout did not reach the SQL predicate that rejected it")
	}

	stored, err := f.svcB.Get(f.ctx, job.ID)
	if err != nil {
		t.Fatalf("get expired job: %v", err)
	}
	if stored.State != string(project.DelegateJobFailed) || stored.ResultCode != "lease_expired_indeterminate" {
		t.Fatalf("stored job = %+v, want failed/lease_expired_indeterminate", stored)
	}
	if stored.LeaseGeneration != lease.Generation {
		t.Fatalf("lease generation = %d, want the expired generation %d", stored.LeaseGeneration, lease.Generation)
	}
}

// TestJobWriterCloseRacesSubmissionsWithoutLeak closes the writer while
// submitters are still sending: every accepted operation completes and the
// writer goroutine is joined.
func TestJobWriterCloseRacesSubmissionsWithoutLeak(t *testing.T) {
	before := runtime.NumGoroutine()
	mutator := newFakeMutator()
	mutator.delay = time.Millisecond
	writer := NewJobWriter(mutator, 2)

	var wg sync.WaitGroup
	var accepted atomic.Int64
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := writer.Submit(context.Background(), WriteOp{JobID: "job", Generation: 1, Kind: WriteHeartbeat, Run: mutator.op("heartbeat")})
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, ErrWriterClosed) {
				t.Errorf("submit during close: %v", err)
			}
		}()
	}
	if err := writer.Close(context.Background()); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	wg.Wait()
	if got, want := mutator.count("heartbeat"), int(accepted.Load()); got != want {
		t.Fatalf("completed mutations = %d, accepted = %d", got, want)
	}
	requireNoGoroutineLeak(t, before)
}
