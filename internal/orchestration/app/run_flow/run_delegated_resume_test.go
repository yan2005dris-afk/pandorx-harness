package run_flow_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

func TestRunDelegatedResumeContinuesLatestWorkerSessionInSameLineage(t *testing.T) {
	tests := []struct {
		name             string
		previousSessions []string
	}{
		{name: "first resume", previousSessions: []string{"worker-session-1"}},
		{name: "latest worker session", previousSessions: []string{"worker-session-1", "worker-session-2"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			sink := newMemorySink()
			svc := run_flow.NewService()

			worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "initial work", SessionID: test.previousSessions[0]}}}
			req := delegatedRequest(worker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
			req.RequireReviewApproval = true
			initial, err := svc.RunDelegated(ctx, req)
			if err != nil {
				t.Fatalf("initial RunDelegated: %v", err)
			}
			if initial.TerminalState != sdomain.StateAwaitingReviewApproval {
				t.Fatalf("initial state = %q, want %q", initial.TerminalState, sdomain.StateAwaitingReviewApproval)
			}

			for i := 1; i < len(test.previousSessions); i++ {
				worker = &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "follow-up work", SessionID: test.previousSessions[i]}}}
				req = delegatedRequest(worker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
				req.ResumeLineageID = initial.Lineage.ID
				req.RequireReviewApproval = true
				continued, err := svc.RunDelegated(ctx, req)
				if err != nil {
					t.Fatalf("resume %d: %v", i, err)
				}
				if got := worker.requests[0].SessionID; got != test.previousSessions[i-1] {
					t.Fatalf("resume %d SessionID = %q, want %q", i, got, test.previousSessions[i-1])
				}
				if continued.Lineage.ID != initial.Lineage.ID {
					t.Fatalf("resume %d lineage ID = %q, want %q", i, continued.Lineage.ID, initial.Lineage.ID)
				}
			}

			worker = &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "final follow-up", SessionID: "worker-session-final"}}}
			req = delegatedRequest(worker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
			req.ResumeLineageID = initial.Lineage.ID
			req.RequireReviewApproval = true
			continued, err := svc.RunDelegated(ctx, req)
			if err != nil {
				t.Fatalf("final resume: %v", err)
			}
			if got, want := worker.requests[0].SessionID, test.previousSessions[len(test.previousSessions)-1]; got != want {
				t.Fatalf("final resume SessionID = %q, want latest %q", got, want)
			}
			if continued.Lineage.ID != initial.Lineage.ID {
				t.Fatalf("lineage ID = %q, want preserved ID %q", continued.Lineage.ID, initial.Lineage.ID)
			}
			steps := continued.Lineage.StepsList()
			if got, want := len(steps), len(test.previousSessions)+1; got != want {
				t.Fatalf("steps = %d, want %d", got, want)
			}
			last, previous := steps[len(steps)-1], steps[len(steps)-2]
			if last.ParentStepID != previous.StepID {
				t.Errorf("resumed step parent = %q, want previous step %q", last.ParentStepID, previous.StepID)
			}
			if last.Sequence != len(test.previousSessions) {
				t.Errorf("resumed step sequence = %d, want %d", last.Sequence, len(test.previousSessions))
			}
		})
	}
}

func TestRunDelegatedResumeRejectsMissingLineageOrWorkerSession(t *testing.T) {
	tests := []struct {
		name      string
		lineageID string
		sessionID string
		wantErr   string
	}{
		{name: "missing lineage", lineageID: "missing-lineage", wantErr: "not found"},
		{name: "worker has no session", sessionID: "", wantErr: "session"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			sink := newMemorySink()
			lineageID := test.lineageID
			if lineageID == "" {
				initialWorker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "initial work", SessionID: test.sessionID}}}
				req := delegatedRequest(initialWorker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
				req.RequireReviewApproval = true
				initial, err := run_flow.NewService().RunDelegated(ctx, req)
				if err != nil {
					t.Fatalf("initial RunDelegated: %v", err)
				}
				lineageID = initial.Lineage.ID
			}

			worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "follow-up work", SessionID: "worker-session-next"}}}
			req := delegatedRequest(worker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
			req.ResumeLineageID = lineageID
			req.RequireReviewApproval = true
			_, err := run_flow.NewService().RunDelegated(ctx, req)
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), test.wantErr) {
				t.Fatalf("RunDelegated error = %v, want it to contain %q", err, test.wantErr)
			}
			if worker.CallCount() != 0 {
				t.Errorf("provider calls = %d, want 0 for invalid resume", worker.CallCount())
			}
		})
	}
}
