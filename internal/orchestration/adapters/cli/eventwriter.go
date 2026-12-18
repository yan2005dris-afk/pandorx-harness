package cli

import (
	"fmt"
	"io"
	"sync"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

var _ run_flow.EventSink = (*EventWriter)(nil)

// EventWriter formats and writes progress events to an io.Writer.
//
// Format: "event lineage=<id> step=<kind> state=<estado> phase=<fase>\n".
// Errors while writing are ignored so a write failure does not abort the run.
// Emit is safe for concurrent use: worker Jobs share one writer, so each line
// is written whole under a mutex.
type EventWriter struct {
	w  io.Writer
	mu sync.Mutex
}

// NewEventWriter creates a new EventWriter that emits formatted events to w.
func NewEventWriter(w io.Writer) *EventWriter {
	return &EventWriter{w: w}
}

// Emit writes a single event line to the underlying writer.
func (ew *EventWriter) Emit(e run_flow.Event) {
	if ew.w == nil {
		return
	}
	job := ""
	if e.JobID != "" {
		job = " job=" + e.JobID
	}
	if e.ResultCode != "" {
		job += " result_code=" + e.ResultCode
	}
	ew.mu.Lock()
	defer ew.mu.Unlock()
	if e.Phase != "" {
		_, _ = fmt.Fprintf(ew.w, "event lineage=%s step=%s state=%s phase=%s%s\n", e.LineageID, e.Step, e.State, e.Phase, job)
	} else {
		_, _ = fmt.Fprintf(ew.w, "event lineage=%s step=%s state=%s%s\n", e.LineageID, e.Step, e.State, job)
	}
}
