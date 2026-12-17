package run_flow

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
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
	states := []sdomain.State{
		sdomain.StatePlanning,
		sdomain.StateAwaitingPlanApproval,
		sdomain.StateImplementing,
		sdomain.StateReviewing,
		sdomain.StateCorrectionRequired,
		sdomain.StateApproved,
		sdomain.StateEscalated,
		sdomain.StateInvalidated,
		sdomain.StateAwaitingReviewApproval,
		sdomain.StateNeedsInput,
	}
	for _, state := range states {
		status := workLogStatus(state)
		entry := &project.WorkLogEntry{
			ID:     "wl_test",
			Kind:   project.WorkKindTask,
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
		state sdomain.State
		want  project.WorkStatus
	}{
		{sdomain.StateApproved, project.WorkStatusDone},
		{sdomain.StateEscalated, project.WorkStatusBlocked},
		{sdomain.StateInvalidated, project.WorkStatusBlocked},
		{sdomain.StateAwaitingPlanApproval, project.WorkStatusBlocked},
		{sdomain.StatePlanning, project.WorkStatusOpen},
		{sdomain.StateImplementing, project.WorkStatusInProgress},
		{sdomain.StateReviewing, project.WorkStatusInProgress},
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
	svc := &Service{workLog: recorder}

	svc.recordWork(context.Background(), RunFlowRequest{Task: "ship the fix"}, sdomain.StateApproved, orchestration.Counters{
		OrchestratorTokensIn:  120,
		OrchestratorTokensOut: 30,
		OrchestratorCostUSD:   0.0042,
	})

	calls := recorder.recorded()
	if len(calls) != 2 {
		t.Fatalf("recorded %d entries, want 2 (task and cost): %+v", len(calls), calls)
	}
	for _, call := range calls {
		entry := &project.WorkLogEntry{
			ID:     "wl_test",
			Kind:   project.WorkKind(call.kind),
			Title:  call.title,
			Body:   call.body,
			Status: project.WorkStatus(call.status),
		}
		if err := entry.Validate(); err != nil {
			t.Errorf("emitted entry %+v does not satisfy the contract: %v", call, err)
		}
	}
	if calls[0].kind != string(project.WorkKindTask) || calls[0].status != string(project.WorkStatusDone) {
		t.Errorf("task entry = %+v, want kind task and status done", calls[0])
	}
	if calls[1].kind != string(project.WorkKindNote) || calls[1].status != string(project.WorkStatusDone) {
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
	svc := &Service{workLog: recorder}

	svc.recordWork(context.Background(), RunFlowRequest{Task: "small run"}, sdomain.StateImplementing, orchestration.Counters{})

	calls := recorder.recorded()
	if len(calls) != 1 {
		t.Fatalf("recorded %d entries, want only the task entry: %+v", len(calls), calls)
	}
	if calls[0].status != string(project.WorkStatusInProgress) {
		t.Errorf("status = %q, want in_progress", calls[0].status)
	}
}

// TestRecordWorkReportsARejectedEntry pins that a real rejection is not
// silent any more: it is named on stderr instead of being discarded.
func TestRecordWorkReportsARejectedEntry(t *testing.T) {
	recorder := &strictWorkLog{err: errors.New("append: unknown status")}
	svc := &Service{workLog: recorder}

	out := captureStderr(t, func() {
		svc.recordWork(context.Background(), RunFlowRequest{Task: "rejected"}, sdomain.StateApproved, orchestration.Counters{OrchestratorCostUSD: 1})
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
	svc := &Service{workLog: recorder}

	svc.captureDecisionBestEffort(context.Background(), RunFlowRequest{Task: "t"}, "lin_1", "implementer",
		"## Decisiones\n- Use SQLite for the mirror\n", false)

	calls := recorder.recorded()
	if len(calls) != 1 {
		t.Fatalf("recorded %d entries, want 1 decision: %+v", len(calls), calls)
	}
	entry := &project.WorkLogEntry{
		ID:     "wl_test",
		Kind:   project.WorkKind(calls[0].kind),
		Title:  calls[0].title,
		Body:   calls[0].body,
		Status: project.WorkStatus(calls[0].status),
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("decision entry %+v does not satisfy the contract: %v", calls[0], err)
	}
}
