package cli_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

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
