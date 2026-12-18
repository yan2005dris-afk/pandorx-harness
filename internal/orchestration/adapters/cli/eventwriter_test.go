package cli_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

type failingWriter struct {
	err error
}

func (f *failingWriter) Write(p []byte) (n int, err error) {
	return 0, f.err
}

func TestEventWriterEmitsStableOneLineFormat(t *testing.T) {
	var buf bytes.Buffer
	writer := orchcli.NewEventWriter(&buf)

	writer.Emit(run_flow.Event{
		LineageID: "lin_12345",
		Step:      "implementer",
		State:     "implementing",
		Phase:     run_flow.EventPhaseStart,
	})
	writer.Emit(run_flow.Event{
		LineageID: "lin_12345",
		Step:      "implementer",
		State:     "implementing",
		Phase:     run_flow.EventPhaseEnd,
	})
	writer.Emit(run_flow.Event{
		LineageID: "lin_12345",
		Step:      "specs-contract",
		State:     "reviewing",
		Phase:     run_flow.EventPhaseStart,
	})
	writer.Emit(run_flow.Event{
		LineageID: "lin_12345",
		Step:      "terminal",
		State:     "approved",
		Phase:     run_flow.EventPhaseEnd,
	})

	expected := "event lineage=lin_12345 step=implementer state=implementing phase=start\n" +
		"event lineage=lin_12345 step=implementer state=implementing phase=end\n" +
		"event lineage=lin_12345 step=specs-contract state=reviewing phase=start\n" +
		"event lineage=lin_12345 step=terminal state=approved phase=end\n"

	got := buf.String()
	if got != expected {
		t.Fatalf("got output:\n%q\nwant:\n%q", got, expected)
	}

	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	for i, line := range lines {
		fields := strings.Split(line, " ")
		if len(fields) != 5 {
			t.Errorf("line %d has %d fields, want 5: %q", i, len(fields), line)
		}
		if fields[0] != "event" {
			t.Errorf("line %d missing 'event' prefix: %q", i, line)
		}
		if !strings.HasPrefix(fields[1], "lineage=") {
			t.Errorf("line %d missing 'lineage=': %q", i, line)
		}
		if !strings.HasPrefix(fields[2], "step=") {
			t.Errorf("line %d missing 'step=': %q", i, line)
		}
		if !strings.HasPrefix(fields[3], "state=") {
			t.Errorf("line %d missing 'state=': %q", i, line)
		}
		if !strings.HasPrefix(fields[4], "phase=") {
			t.Errorf("line %d missing 'phase=': %q", i, line)
		}
	}
}

func TestEventWriterDoesNotPanicOnBrokenWriter(t *testing.T) {
	fw := &failingWriter{err: errors.New("write failure")}
	writer := orchcli.NewEventWriter(fw)

	// Should not panic or fail
	writer.Emit(run_flow.Event{
		LineageID: "lin_fail",
		Step:      "implementer",
		State:     "implementing",
	})
}

// overlapWriter records every Write and flags any two writes in progress at
// the same time: concurrent Emits share one EventWriter, so a line must be
// written whole and alone.
type overlapWriter struct {
	mu       sync.Mutex
	lines    []string
	inWrite  bool
	overlaps int
}

func (w *overlapWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	if w.inWrite {
		w.overlaps++
	}
	w.inWrite = true
	w.mu.Unlock()

	// Widen the window so an unserialized Emit would overlap.
	time.Sleep(50 * time.Microsecond)

	w.mu.Lock()
	w.lines = append(w.lines, string(p))
	w.inWrite = false
	w.mu.Unlock()
	return len(p), nil
}

// TestEventWriterSerializesConcurrentEmits proves the shared worker sink
// writes one complete line per Emit with no interleaving under concurrency.
func TestEventWriterSerializesConcurrentEmits(t *testing.T) {
	sink := &overlapWriter{}
	writer := orchcli.NewEventWriter(sink)
	const goroutines, perGoroutine = 8, 40
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < perGoroutine; i++ {
				writer.Emit(run_flow.Event{
					LineageID: fmt.Sprintf("lin-%02d-%03d", g, i),
					Step:      "implementer",
					State:     "implementing",
					Phase:     run_flow.EventPhaseStart,
				})
			}
		}(g)
	}
	wg.Wait()

	if sink.overlaps != 0 {
		t.Fatalf("concurrent Emits overlapped %d times", sink.overlaps)
	}
	if len(sink.lines) != goroutines*perGoroutine {
		t.Fatalf("recorded writes = %d, want %d", len(sink.lines), goroutines*perGoroutine)
	}
	for _, line := range sink.lines {
		if strings.Count(line, "event ") != 1 || !strings.HasPrefix(line, "event lineage=") || !strings.HasSuffix(line, "\n") {
			t.Fatalf("torn event line %q", line)
		}
	}
}
