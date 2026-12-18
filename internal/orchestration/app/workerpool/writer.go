package workerpool

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// JobStateMutator is the Job-state write port of the worker. Each operation
// keeps its SQL lease compare-and-set: the writer orders calls, never replaces it.
type JobStateMutator interface {
	StartAttempt(ctx context.Context, lease delegate_jobs.Lease, startedAt time.Time) error
	Heartbeat(ctx context.Context, lease delegate_jobs.Lease, leaseExpiresAt time.Time) error
	Complete(ctx context.Context, lease delegate_jobs.Lease, lineageID, stepID, output string, finishedAt time.Time) error
	Fail(ctx context.Context, lease delegate_jobs.Lease, errorMessage string, finishedAt time.Time) error
	FailProvider(ctx context.Context, lease delegate_jobs.Lease, lineageID, code, message string, finishedAt time.Time) error
	FailExecutionTimeout(ctx context.Context, lease delegate_jobs.Lease, lineageID, stepID, output, resultCode, message, detail string, finishedAt time.Time) error
	ScheduleRetryWithDetail(ctx context.Context, lease delegate_jobs.Lease, decision project.DelegateRecoveryDecision, errorCode string, failedAt, nextAttemptAt time.Time, detail string) error
	PauseNeedsInput(ctx context.Context, lease delegate_jobs.Lease, question, lineageID, stepID string) error
	PauseAwaitingReview(ctx context.Context, lease delegate_jobs.Lease, lineageID, stepID, output string) error
	Skip(ctx context.Context, lease delegate_jobs.Lease, reason string, finishedAt time.Time) error
	ConfirmCancellation(ctx context.Context, lease delegate_jobs.Lease, lineageID, stepID, output string, finishedAt time.Time) error
}

// WriteKind classifies one Job-state mutation for the single precedence table:
// human cancellation > execution timeout > lost lease > normal result.
type WriteKind int

const (
	// WriteHeartbeat renews the lease and detects cancellation or lease loss.
	WriteHeartbeat WriteKind = iota
	// WriteAttemptStart records the start of the accepted attempt.
	WriteAttemptStart
	// WriteTerminal publishes the normal end of the execution.
	WriteTerminal
	// WriteTimeout is the #161 execution timeout: it outranks a normal result
	// and a lost lease and yields to a human cancellation.
	WriteTimeout
	// WriteCancellation confirms a human cancellation: it outranks all.
	WriteCancellation
)

var (
	// ErrWriterClosed reports a submission after the writer was closed.
	ErrWriterClosed = errors.New("worker: job writer closed")
	// ErrTerminalLatched reports a write refused after the Job terminalized.
	ErrTerminalLatched = errors.New("worker: job already terminal")
	// ErrTimeoutRequested reports a write superseded by a timeout.
	ErrTimeoutRequested = errors.New("worker: execution timeout requested")
)

// WriteOp is one Job-state mutation. Run executes in the writer goroutine and
// must not submit to the same writer.
type WriteOp struct {
	JobID      string
	Generation int64
	Kind       WriteKind
	Run        func(JobStateMutator) error

	result chan error
}

func (op WriteOp) finish(err error) {
	if op.result != nil {
		op.result <- err
	}
}

type jobWriteKey struct {
	jobID      string
	generation int64
}

// jobWriteState is the in-memory view of one attempt: ordering only.
type jobWriteState struct {
	terminal  bool
	cancelled bool
	timedOut  bool
}

// JobWriter serializes every Job-state mutation of one worker process. One
// goroutine consumes a bounded queue and keeps, per attempt, the observed
// causes and a terminal latch for ordering only: the SQL lease still decides.
type JobWriter struct {
	mutator JobStateMutator
	queue   chan WriteOp
	done    chan struct{}

	sendMu    sync.RWMutex // shared by submitters, exclusive to Close
	closed    bool
	closeOnce sync.Once

	stateMu sync.Mutex
	states  map[jobWriteKey]*jobWriteState
}

// NewJobWriter starts the single writer of a worker process with a queue of
// 4×concurrency operations, one in flight per heartbeat and terminal path.
func NewJobWriter(mutator JobStateMutator, concurrency int) *JobWriter {
	if concurrency < 1 {
		concurrency = 1
	}
	w := &JobWriter{
		mutator: mutator,
		queue:   make(chan WriteOp, 4*concurrency),
		done:    make(chan struct{}),
		states:  make(map[jobWriteKey]*jobWriteState),
	}
	go w.run()
	return w
}

// Submit enqueues op and waits for its result, the writer close, or ctx end. A
// canceled wait does not cancel an operation already queued.
func (w *JobWriter) Submit(ctx context.Context, op WriteOp) error {
	if op.Run == nil {
		return errors.New("worker: job write without operation")
	}
	op.result = make(chan error, 1)
	w.sendMu.RLock()
	if w.closed {
		w.sendMu.RUnlock()
		return ErrWriterClosed
	}
	select {
	case w.queue <- op:
		w.sendMu.RUnlock()
	case <-ctx.Done():
		w.sendMu.RUnlock()
		return ctx.Err()
	}
	select {
	case err := <-op.result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Close stops accepting operations, drains the queue and joins the writer. It
// is idempotent; ctx only bounds the wait.
func (w *JobWriter) Close(ctx context.Context) error {
	w.closeOnce.Do(func() {
		w.sendMu.Lock()
		w.closed = true
		close(w.queue)
		w.sendMu.Unlock()
	})
	select {
	case <-w.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CancellationRequested reports whether a human cancellation was observed.
func (w *JobWriter) CancellationRequested(jobID string, generation int64) bool {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	state := w.states[jobWriteKey{jobID: jobID, generation: generation}]
	return state != nil && state.cancelled
}

// Release forgets the state of a finished attempt after its last write.
func (w *JobWriter) Release(jobID string, generation int64) {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	delete(w.states, jobWriteKey{jobID: jobID, generation: generation})
}

func (w *JobWriter) run() {
	defer close(w.done)
	for op := range w.queue {
		w.handle(op)
	}
}

func (w *JobWriter) handle(op WriteOp) {
	key := jobWriteKey{jobID: op.JobID, generation: op.Generation}
	w.stateMu.Lock()
	state := w.states[key]
	if state == nil {
		state = &jobWriteState{}
		w.states[key] = state
	}
	terminal, cancelled, timedOut := state.terminal, state.cancelled, state.timedOut
	w.stateMu.Unlock()

	if terminal {
		if op.Kind == WriteHeartbeat {
			// A late heartbeat is dropped: it must not cancel a finished execution.
			op.finish(nil)
			return
		}
		op.finish(ErrTerminalLatched)
		return
	}
	// The table: a normal result yields to a timeout and a cancellation, and a
	// timeout yields to a cancellation. A lost lease is not latched here: the
	// terminal write still reaches the SQL predicate, which decides.
	switch {
	case op.Kind == WriteTerminal && cancelled, op.Kind == WriteTimeout && cancelled:
		op.finish(delegate_jobs.ErrCancellationRequested)
		return
	case op.Kind == WriteTerminal && timedOut:
		op.finish(ErrTimeoutRequested)
		return
	}
	if op.Kind == WriteTimeout {
		// The timeout is known at submission, even if the write loses the lease.
		w.stateMu.Lock()
		state.timedOut = true
		w.stateMu.Unlock()
	}
	err := op.Run(w.mutator)

	w.stateMu.Lock()
	switch {
	case err == nil && op.Kind != WriteHeartbeat && op.Kind != WriteAttemptStart:
		state.terminal = true
		if op.Kind == WriteCancellation {
			state.cancelled = true
		}
	case errors.Is(err, delegate_jobs.ErrCancellationRequested):
		state.cancelled = true
	}
	w.stateMu.Unlock()
	op.finish(err)
}
