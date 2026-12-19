package run_flow_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// resumeWorker runs one delegated turn to a review checkpoint and resumes it
// with a worker whose declaration is the test's. It returns the resumed worker
// and the session the first turn left behind.
func resumeWorker(t *testing.T, capabilities *run_flow.ProviderCapabilitySet) (*scriptedProvider, string) {
	t.Helper()
	ctx := context.Background()
	sink := newMemorySink()
	svc := run_flow.NewService()

	const previousSession = "worker-session-1"
	initialWorker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "initial work", SessionID: previousSession}}}
	req := delegatedRequest(initialWorker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
	req.RequireReviewApproval = true
	initial, err := svc.RunDelegated(ctx, req)
	if err != nil {
		t.Fatalf("initial RunDelegated: %v", err)
	}
	if initial.TerminalState != sdomain.StateAwaitingReviewApproval {
		t.Fatalf("initial state = %q, want %q", initial.TerminalState, sdomain.StateAwaitingReviewApproval)
	}

	worker := &scriptedProvider{
		name:         "mock",
		capabilities: capabilities,
		resp:         []run_flow.ProviderResponse{{Output: "follow-up work"}},
	}
	req = delegatedRequest(worker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
	req.ResumeLineageID = initial.Lineage.ID
	req.RequireReviewApproval = true
	if _, err := svc.RunDelegated(ctx, req); err != nil {
		t.Fatalf("resume RunDelegated: %v", err)
	}
	if len(worker.requests) == 0 {
		t.Fatal("the resumed worker was not invoked")
	}
	return worker, previousSession
}

// TestReplayWithoutSessionContinuity is A41.2: an adapter that cannot continue
// a session receives the history and no session id it could not use.
func TestReplayWithoutSessionContinuity(t *testing.T) {
	none := run_flow.ProviderCapabilitySet{}
	worker, _ := resumeWorker(t, &none)

	got := worker.requests[0]
	if got.SessionID != "" {
		t.Fatalf("SessionID = %q, want empty without session continuity", got.SessionID)
	}
	if len(got.History) == 0 {
		t.Fatal("History is empty: the thread was neither resumed nor replayed")
	}
	if !strings.Contains(historyText(got.History), "initial work") {
		t.Fatalf("History = %#v, want the prior worker output replayed", got.History)
	}
}

// TestResumeWithSessionContinuity is A41.2: an adapter that declares the
// capability continues the session and does not resend the history.
func TestResumeWithSessionContinuity(t *testing.T) {
	session := run_flow.ProviderCapabilitySet{SessionContinuity: true}
	worker, previousSession := resumeWorker(t, &session)

	got := worker.requests[0]
	if got.SessionID != previousSession {
		t.Fatalf("SessionID = %q, want %q", got.SessionID, previousSession)
	}
	if len(got.History) != 0 {
		t.Fatalf("History = %#v, want none when the session is resumed", got.History)
	}
}

// TestRunRejectsRequiredCapabilityBeforeInvoking is A41.2/S8: the requirement
// is checked against the step adapter before the provider is called.
func TestRunRejectsRequiredCapabilityBeforeInvoking(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	none := run_flow.ProviderCapabilitySet{}
	orchestrator := &scriptedProvider{name: "a", capabilities: &none, resp: []run_flow.ProviderResponse{{Output: "the plan"}}}
	providers := []run_flow.Provider{
		orchestrator,
		&scriptedProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: "the code"}}},
		&scriptedProvider{name: "c", resp: []run_flow.ProviderResponse{{Output: "the review"}}},
	}

	_, err = run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", Providers: providers, Sink: newMemorySink(),
		RequiredCapabilities: []string{run_flow.ProviderCapabilityLiveOutput},
	})
	var unavailable *run_flow.CapabilityUnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("Run error = %v, want *CapabilityUnavailableError", err)
	}
	if unavailable.Provider != "a" || unavailable.Code() != run_flow.ProviderCapabilityUnavailable {
		t.Fatalf("error = %#v, want provider a and code %s", unavailable, run_flow.ProviderCapabilityUnavailable)
	}
	if orchestrator.CallCount() != 0 {
		t.Fatalf("provider calls = %d, want 0: the requirement must reject before invoking", orchestrator.CallCount())
	}
}

// historyText flattens a replayed history for assertions.
func historyText(turns []run_flow.Turn) string {
	var b strings.Builder
	for _, turn := range turns {
		b.WriteString(turn.Content)
		b.WriteString("\n")
	}
	return b.String()
}
