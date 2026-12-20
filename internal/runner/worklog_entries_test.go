package runner

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/state"
)

// workLogCall is one entry the service asked the recorder to append.
type workLogCall struct {
	kind   string
	title  string
	body   string
	status string
}

// strictWorkLog is a WorkLogRecorder that keeps the calls and can fail them.
type strictWorkLog struct {
	mu    sync.Mutex
	calls []workLogCall
	err   error
}

func (r *strictWorkLog) RecordWork(_ context.Context, kind, title, body, status string, _ []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	r.calls = append(r.calls, workLogCall{kind: kind, title: title, body: body, status: status})
	return nil
}

func (r *strictWorkLog) recorded() []workLogCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]workLogCall(nil), r.calls...)
}

// captureStderr runs fn and returns what it wrote to standard error.
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	original := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stderr = writer
	defer func() { os.Stderr = original }()

	fn()

	if err := writer.Close(); err != nil {
		t.Fatalf("close stderr: %v", err)
	}
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read stderr: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close reader: %v", err)
	}
	return string(out)
}

// TestWorkLogStatusIsAlwaysAContractStatus pins that every lineage state maps
// onto a status the work-log contract accepts: the lineage vocabulary is not
// the work-log vocabulary.
func TestWorkLogStatusIsAlwaysAContractStatus(t *testing.T) {
	states := []state.State{
		state.StatePlanning,
		state.StateAwaitingPlanApproval,
		state.StateImplementing,
		state.StateReviewing,
		state.StateCorrectionRequired,
		state.StateApproved,
		state.StateEscalated,
		state.StateInvalidated,
		state.StateAwaitingReviewApproval,
		state.StateNeedsInput,
	}
	for _, state := range states {
		status := workLogStatus(state)
		entry := &memory.WorkLogEntry{
			ID:     "wl_test",
			Kind:   memory.WorkKindTask,
			Title:  "a unit of work",
			Status: status,
		}
		if err := entry.Validate(); err != nil {
			t.Errorf("state %q maps to status %q, which the contract rejects: %v", state, status, err)
		}
	}
}

// TestWorkLogStatusKeepsTheTerminalMeaning pins the mapping that matters for
// a later session: an approved run is done, and a failed one is not.
func TestWorkLogStatusKeepsTheTerminalMeaning(t *testing.T) {
	cases := []struct {
		state state.State
		want  memory.WorkStatus
	}{
		{state.StateApproved, memory.WorkStatusDone},
		{state.StateEscalated, memory.WorkStatusBlocked},
		{state.StateInvalidated, memory.WorkStatusBlocked},
		{state.StateAwaitingPlanApproval, memory.WorkStatusBlocked},
		{state.StatePlanning, memory.WorkStatusOpen},
		{state.StateImplementing, memory.WorkStatusInProgress},
		{state.StateReviewing, memory.WorkStatusInProgress},
	}
	for _, tc := range cases {
		if got := workLogStatus(tc.state); got != tc.want {
			t.Errorf("workLogStatus(%q) = %q, want %q", tc.state, got, tc.want)
		}
	}
}

// TestRecordWorkEmitsEntriesTheContractAccepts pins that the task and the
// cost entries are no longer dropped: both validate against the v1 contract.
func TestRecordWorkEmitsEntriesTheContractAccepts(t *testing.T) {
	recorder := &strictWorkLog{}
	svc := &RunFlowService{workLog: recorder}

	svc.recordWork(context.Background(), RunFlowRequest{Task: "ship the fix"}, state.StateApproved, orchestration.Counters{
		OrchestratorTokensIn:  120,
		OrchestratorTokensOut: 30,
		OrchestratorCostUSD:   0.0042,
	})

	calls := recorder.recorded()
	if len(calls) != 2 {
		t.Fatalf("recorded %d entries, want 2 (task and cost): %+v", len(calls), calls)
	}
	for _, call := range calls {
		entry := &memory.WorkLogEntry{
			ID:     "wl_test",
			Kind:   memory.WorkKind(call.kind),
			Title:  call.title,
			Body:   call.body,
			Status: memory.WorkStatus(call.status),
		}
		if err := entry.Validate(); err != nil {
			t.Errorf("emitted entry %+v does not satisfy the contract: %v", call, err)
		}
	}
	if calls[0].kind != string(memory.WorkKindTask) || calls[0].status != string(memory.WorkStatusDone) {
		t.Errorf("task entry = %+v, want kind task and status done", calls[0])
	}
	if calls[1].kind != string(memory.WorkKindNote) || calls[1].status != string(memory.WorkStatusDone) {
		t.Errorf("cost entry = %+v, want kind note and status done", calls[1])
	}
	if !strings.Contains(calls[1].body, "orchestrator_tokens_in=120") || !strings.Contains(calls[1].body, "orchestrator_cost_usd=0.004200") {
		t.Errorf("cost body = %q, want the counters", calls[1].body)
	}
}

// TestRecordWorkWithoutCountersSkipsTheCostEntry pins that a run with no
// counters still records the task entry and nothing else.
func TestRecordWorkWithoutCountersSkipsTheCostEntry(t *testing.T) {
	recorder := &strictWorkLog{}
	svc := &RunFlowService{workLog: recorder}

	svc.recordWork(context.Background(), RunFlowRequest{Task: "small run"}, state.StateImplementing, orchestration.Counters{})

	calls := recorder.recorded()
	if len(calls) != 1 {
		t.Fatalf("recorded %d entries, want only the task entry: %+v", len(calls), calls)
	}
	if calls[0].status != string(memory.WorkStatusInProgress) {
		t.Errorf("status = %q, want in_progress", calls[0].status)
	}
}

// TestRecordWorkReportsARejectedEntry pins that a real rejection is not
// silent any more: it is named on stderr instead of being discarded.
func TestRecordWorkReportsARejectedEntry(t *testing.T) {
	recorder := &strictWorkLog{err: errors.New("append: unknown status")}
	svc := &RunFlowService{workLog: recorder}

	out := captureStderr(t, func() {
		svc.recordWork(context.Background(), RunFlowRequest{Task: "rejected"}, state.StateApproved, orchestration.Counters{OrchestratorCostUSD: 1})
	})

	for _, want := range []string{"task", "orchestrator cost", "unknown status"} {
		if !strings.Contains(out, want) {
			t.Errorf("stderr = %q, want it to mention %q", out, want)
		}
	}
}

// TestDecisionFallbackUsesAContractStatus pins that the decision the post-hook
// writes through the work log is valid too: it used to carry the status
// "completed", which the contract rejects.
func TestDecisionFallbackUsesAContractStatus(t *testing.T) {
	recorder := &strictWorkLog{}
	svc := &RunFlowService{workLog: recorder}

	svc.captureDecisionBestEffort(context.Background(), RunFlowRequest{Task: "t"}, "lin_1", "implementer",
		"## Decisiones\n- Use SQLite for the mirror\n", false)

	calls := recorder.recorded()
	if len(calls) != 1 {
		t.Fatalf("recorded %d entries, want 1 decision: %+v", len(calls), calls)
	}
	entry := &memory.WorkLogEntry{
		ID:     "wl_test",
		Kind:   memory.WorkKind(calls[0].kind),
		Title:  calls[0].title,
		Body:   calls[0].body,
		Status: memory.WorkStatus(calls[0].status),
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("decision entry %+v does not satisfy the contract: %v", calls[0], err)
	}
}
