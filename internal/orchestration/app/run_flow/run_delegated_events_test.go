package run_flow_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

type fakeEventSink struct {
	mu     sync.Mutex
	events []run_flow.Event
}

func (f *fakeEventSink) Emit(e run_flow.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
}

func (f *fakeEventSink) Events() []run_flow.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]run_flow.Event, len(f.events))
	copy(out, f.events)
	return out
}

func TestRunDelegatedEmitsEvents(t *testing.T) {
	tests := []struct {
		name         string
		workerResp   []run_flow.ProviderResponse
		reviewerResp []run_flow.ProviderResponse
		workerErr    error
		expectError  bool
		wantEvents   []struct {
			step  string
			state string
			phase run_flow.EventPhase
		}
	}{
		{
			name: "successful run approved",
			workerResp: []run_flow.ProviderResponse{
				{Output: "the work", DurationMs: 10},
			},
			reviewerResp: []run_flow.ProviderResponse{
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
			},
			wantEvents: []struct {
				step  string
				state string
				phase run_flow.EventPhase
			}{
				{step: "implementer", state: string(sdomain.StateImplementing), phase: run_flow.EventPhaseStart},
				{step: "implementer", state: string(sdomain.StateImplementing), phase: run_flow.EventPhaseEnd},
				{step: "specs-contract", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "specs-contract", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "reuse-cohesion", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "reuse-cohesion", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "complexity-clarity", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "complexity-clarity", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "security-resilience", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "security-resilience", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "adversarial-invariants", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "adversarial-invariants", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "terminal", state: string(sdomain.StateApproved), phase: run_flow.EventPhaseEnd},
			},
		},
		{
			name: "failing worker run emits terminal invalidated",
			workerResp: []run_flow.ProviderResponse{
				{Output: "will fail"},
			},
			workerErr:   errors.New("provider error"),
			expectError: true,
			wantEvents: []struct {
				step  string
				state string
				phase run_flow.EventPhase
			}{
				{step: "implementer", state: string(sdomain.StateImplementing), phase: run_flow.EventPhaseStart},
				{step: "terminal", state: string(sdomain.StateInvalidated), phase: run_flow.EventPhaseEnd},
			},
		},
		{
			name: "correction cycle then approved",
			workerResp: []run_flow.ProviderResponse{
				{Output: "initial work", DurationMs: 10},
				{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\ncorrected work", DurationMs: 10},
			},
			reviewerResp: []run_flow.ProviderResponse{
				// First pass finds something fixable on risk
				{
					Output: "finding", DurationMs: 10,
					Findings: []orchestration.Finding{
						{Severity: orchestration.SeverityMinor, Location: "file.go:1", Claim: "fix this"},
					},
				},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				// Second pass passes all
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
				{Output: "ok", DurationMs: 10},
			},
			wantEvents: []struct {
				step  string
				state string
				phase run_flow.EventPhase
			}{
				{step: "implementer", state: string(sdomain.StateImplementing), phase: run_flow.EventPhaseStart},
				{step: "implementer", state: string(sdomain.StateImplementing), phase: run_flow.EventPhaseEnd},
				{step: "specs-contract", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "specs-contract", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "reuse-cohesion", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "reuse-cohesion", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "complexity-clarity", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "complexity-clarity", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "security-resilience", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "security-resilience", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "adversarial-invariants", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "adversarial-invariants", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "correction", state: string(sdomain.StateImplementing), phase: run_flow.EventPhaseStart},
				{step: "correction", state: string(sdomain.StateImplementing), phase: run_flow.EventPhaseEnd},
				{step: "specs-contract", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "specs-contract", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "reuse-cohesion", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "reuse-cohesion", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "complexity-clarity", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "complexity-clarity", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "security-resilience", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "security-resilience", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "adversarial-invariants", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseStart},
				{step: "adversarial-invariants", state: string(sdomain.StateReviewing), phase: run_flow.EventPhaseEnd},
				{step: "terminal", state: string(sdomain.StateApproved), phase: run_flow.EventPhaseEnd},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			worker := &scriptedProvider{name: "mock", resp: tc.workerResp}
			if tc.workerErr != nil {
				worker.resp = nil
				// Let Complete fail
			}
			reviewer := &scriptedProvider{name: "mock", resp: tc.reviewerResp}
			sink := newMemorySink()
			materializer := &delegatedMaterializer{}
			fakeSink := &fakeEventSink{}

			req := delegatedRequest(worker, reviewer, sink, materializer)
			req.Events = fakeSink
			if tc.workerErr != nil {
				// use nil/broken provider or mock error provider
				req.WorkerProvider = &errorProvider{err: tc.workerErr}
			}

			res, err := run_flow.NewService().RunDelegated(context.Background(), req)
			if tc.expectError {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			}

			events := fakeSink.Events()
			if len(events) != len(tc.wantEvents) {
				t.Fatalf("got %d events, want %d; events=%+v", len(events), len(tc.wantEvents), events)
			}

			lineageID := ""
			if res != nil && res.Lineage != nil {
				lineageID = res.Lineage.ID
			}

			for i, we := range tc.wantEvents {
				got := events[i]
				if got.Step != we.step {
					t.Errorf("event[%d].Step = %q, want %q", i, got.Step, we.step)
				}
				if got.State != we.state {
					t.Errorf("event[%d].State = %q, want %q", i, got.State, we.state)
				}
				if got.Phase != we.phase {
					t.Errorf("event[%d].Phase = %q, want %q", i, got.Phase, we.phase)
				}
				if lineageID != "" && got.LineageID != lineageID {
					t.Errorf("event[%d].LineageID = %q, want %q", i, got.LineageID, lineageID)
				}
				// Verify absence of agent output or prompts in Event
				if strings.Contains(got.Step, "the work") || strings.Contains(got.State, "the work") {
					t.Errorf("event[%d] leaked agent output", i)
				}
			}
		})
	}
}

// blockingProvider blocks during Complete until unblocked, allowing inspection of in-flight lineage.
type blockingProvider struct {
	started   chan struct{}
	proceed   chan struct{}
	output    string
	startTime time.Time
}

func newBlockingProvider(output string) *blockingProvider {
	return &blockingProvider{
		started: make(chan struct{}),
		proceed: make(chan struct{}),
		output:  output,
	}
}

func (b *blockingProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	b.startTime = time.Now().UTC()
	close(b.started)
	<-b.proceed
	return run_flow.ProviderResponse{
		Output:     b.output,
		DurationMs: time.Since(b.startTime).Milliseconds(),
	}, nil
}

func (b *blockingProvider) CountChangedLines(a, c string) int { return 0 }
func (b *blockingProvider) Name() string                      { return "blocking" }

// TestLiveProgressStatusMeasuresStartBeforeEndAndInFlightObservation tests S1, S2, and S5.
func TestLiveProgressStatusMeasuresStartBeforeEndAndInFlightObservation(t *testing.T) {
	worker := newBlockingProvider("the work")
	reviewer := &scriptedProvider{
		name: "mock",
		resp: []run_flow.ProviderResponse{
			{Output: "ok", DurationMs: 10},
			{Output: "ok", DurationMs: 10},
			{Output: "ok", DurationMs: 10},
			{Output: "ok", DurationMs: 10},
			{Output: "ok", DurationMs: 10},
		},
	}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}
	fakeSink := &fakeEventSink{}

	req := delegatedRequest(nil, reviewer, sink, materializer)
	req.WorkerProvider = worker
	req.Events = fakeSink

	errCh := make(chan error, 1)
	var res *run_flow.DelegatedRunResult

	go func() {
		var err error
		res, err = run_flow.NewService().RunDelegated(context.Background(), req)
		errCh <- err
	}()

	// Wait until worker starts
	<-worker.started

	// Verify events so far: should have at least start(implementer)
	eventsMid := fakeSink.Events()
	if len(eventsMid) == 0 {
		t.Fatal("expected at least 1 event while worker is running")
	}
	if eventsMid[0].Step != "implementer" || eventsMid[0].Phase != run_flow.EventPhaseStart {
		t.Fatalf("first event should be start(implementer), got %+v", eventsMid[0])
	}

	// Verify lineage in sink has CurrentStep set (S2, S5)
	lineageID := eventsMid[0].LineageID
	midLineage, err := sink.Load(context.Background(), lineageID)
	if err != nil {
		t.Fatalf("failed to load lineage from sink during execution: %v", err)
	}
	if midLineage == nil {
		t.Fatal("lineage not found in sink during execution")
	}
	curr := midLineage.CurrentStepInfo()
	if curr == nil {
		t.Fatal("expected CurrentStepInfo to be non-nil while step is in progress")
	}
	if curr.Kind != orchestration.StepKindImplementer {
		t.Fatalf("expected CurrentStep kind implementer, got %q", curr.Kind)
	}
	if curr.StartedAt.After(worker.startTime) {
		t.Fatalf("started_at %v should precede or equal provider start time %v", curr.StartedAt, worker.startTime)
	}

	// Unblock worker and let delegation finish
	time.Sleep(20 * time.Millisecond) // ensure duration elapsed
	close(worker.proceed)

	if err := <-errCh; err != nil {
		t.Fatalf("RunDelegated failed: %v", err)
	}

	// S2 after completion: CurrentStep must be nil
	finalLineage, err := sink.Load(context.Background(), lineageID)
	if err != nil {
		t.Fatalf("load final lineage: %v", err)
	}
	if finalLineage.CurrentStepInfo() != nil {
		t.Fatalf("expected CurrentStepInfo to be nil after completion, got %+v", finalLineage.CurrentStepInfo())
	}
	if len(finalLineage.StepsList()) == 0 {
		t.Fatal("expected sealed steps in final lineage")
	}

	// S1: Verify start was before end
	allEvents := fakeSink.Events()
	if len(allEvents) < 2 {
		t.Fatalf("expected multiple events, got %d", len(allEvents))
	}
	if allEvents[0].Phase != run_flow.EventPhaseStart {
		t.Errorf("event[0] phase = %q, want start", allEvents[0].Phase)
	}
	if allEvents[1].Phase != run_flow.EventPhaseEnd {
		t.Errorf("event[1] phase = %q, want end", allEvents[1].Phase)
	}
	_ = res
}

type errorProvider struct {
	err error
}

func (e *errorProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	return run_flow.ProviderResponse{}, e.err
}

func (e *errorProvider) CountChangedLines(a, b string) int {
	return 0
}

func (e *errorProvider) Name() string {
	return "mock"
}
