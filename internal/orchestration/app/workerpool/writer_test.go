package workerpool

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
)

// fakeMutator is the probe the writer serializes. The embedded interface is
// nil: an operation that reaches an unimplemented method panics, while op()
// lets each case name and fail its own write.
type fakeMutator struct {
	JobStateMutator
	mu     sync.Mutex
	calls  []string
	active int
	max    int
	errs   map[string]error
	delay  time.Duration
}

func newFakeMutator() *fakeMutator { return &fakeMutator{errs: map[string]error{}} }

func (f *fakeMutator) setErr(name string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[name] = err
}

func (f *fakeMutator) run(name string) error {
	f.mu.Lock()
	f.active++
	if f.active > f.max {
		f.max = f.active
	}
	f.calls = append(f.calls, name)
	err, delay := f.errs[name], f.delay
	f.mu.Unlock()
	time.Sleep(delay)
	f.mu.Lock()
	f.active--
	f.mu.Unlock()
	return err
}

func (f *fakeMutator) op(name string) func(JobStateMutator) error {
	return func(JobStateMutator) error { return f.run(name) }
}

func (f *fakeMutator) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, call := range f.calls {
		if call == name {
			n++
		}
	}
	return n
}

func (f *fakeMutator) maxConcurrent() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.max
}

func newTestWriter(t *testing.T, concurrency int) (*JobWriter, *fakeMutator) {
	t.Helper()
	mutator := newFakeMutator()
	writer := NewJobWriter(mutator, concurrency)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := writer.Close(ctx); err != nil {
			t.Errorf("close writer: %v", err)
		}
	})
	return writer, mutator
}

func submitTestOp(writer *JobWriter, kind WriteKind, run func(JobStateMutator) error) error {
	return writer.Submit(context.Background(), WriteOp{JobID: "job-1", Generation: 1, Kind: kind, Run: run})
}

// TestJobWriterPrecedence covers the ordered pairs of the table: human
// cancellation > timeout > lost lease.
func TestJobWriterPrecedence(t *testing.T) {
	causes := []struct {
		name string
		kind WriteKind
		err  error
	}{
		{"lease lost", WriteHeartbeat, delegate_jobs.ErrLeaseLost},
		{"timeout", WriteTimeout, errors.New("database busy")},
		{"cancellation", WriteHeartbeat, delegate_jobs.ErrCancellationRequested},
	}
	observe := func(w *JobWriter, m *fakeMutator, cause int) error {
		m.setErr(causes[cause].name, causes[cause].err)
		return submitTestOp(w, causes[cause].kind, m.op(causes[cause].name))
	}
	for i := range causes {
		for j := range causes {
			if i == j {
				continue
			}
			t.Run(causes[i].name+" then "+causes[j].name, func(t *testing.T) {
				w, m := newTestWriter(t, 1)
				observe(w, m, i)
				if err := observe(w, m, j); causes[j].name == "timeout" && causes[i].name == "cancellation" && !errors.Is(err, delegate_jobs.ErrCancellationRequested) {
					t.Fatalf("timeout after cancellation = %v, want cancellation", err)
				}
				want := error(nil)
				for _, cause := range []int{i, j} {
					switch causes[cause].name {
					case "cancellation":
						want = delegate_jobs.ErrCancellationRequested
					case "timeout":
						if want == nil {
							want = ErrTimeoutRequested
						}
					}
				}
				if err := submitTestOp(w, WriteTerminal, m.op("normal")); !errors.Is(err, want) {
					t.Fatalf("normal terminal = %v, want %v", err, want)
				}
			})
		}
	}
}

func TestJobWriterLatchesTerminal(t *testing.T) {
	w, m := newTestWriter(t, 1)
	if err := submitTestOp(w, WriteTerminal, m.op("complete")); err != nil {
		t.Fatalf("terminal: %v", err)
	}
	if err := submitTestOp(w, WriteHeartbeat, m.op("heartbeat")); err != nil {
		t.Fatalf("late heartbeat = %v, want it dropped", err)
	}
	if err := submitTestOp(w, WriteTerminal, m.op("second")); !errors.Is(err, ErrTerminalLatched) {
		t.Fatalf("second terminal = %v, want ErrTerminalLatched", err)
	}
	if got := m.count("heartbeat") + m.count("second"); got != 0 {
		t.Fatalf("%d writes ran after the terminal latch", got)
	}
}

func TestJobWriterSerializesAndCloses(t *testing.T) {
	w, m := newTestWriter(t, 2)
	m.delay = time.Millisecond
	var wg sync.WaitGroup
	var accepted atomic.Int64
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := w.Submit(context.Background(), WriteOp{JobID: "job", Generation: 1, Kind: WriteHeartbeat, Run: m.op("heartbeat")})
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, ErrWriterClosed) {
				t.Errorf("submit: %v", err)
			}
		}()
	}
	if err := w.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
	wg.Wait()
	if got, want := m.count("heartbeat"), int(accepted.Load()); got != want {
		t.Fatalf("completed mutations = %d, accepted = %d", got, want)
	}
	if max := m.maxConcurrent(); max > 1 {
		t.Fatalf("max concurrent mutations = %d, want at most 1", max)
	}
	if accepted.Load() > 0 && m.maxConcurrent() != 1 {
		t.Fatalf("max concurrent mutations = %d, want 1 with accepted work", m.maxConcurrent())
	}
	if err := w.Submit(context.Background(), WriteOp{JobID: "job", Generation: 1, Kind: WriteHeartbeat, Run: m.op("heartbeat")}); !errors.Is(err, ErrWriterClosed) {
		t.Fatalf("submit after close = %v, want ErrWriterClosed", err)
	}
	if err := w.Close(context.Background()); err != nil {
		t.Fatalf("second close = %v, want nil", err)
	}
}
