package runner_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"github.com/yan2005dris-afk/pandorx/internal/state"
	"github.com/yan2005dris-afk/pandorx/internal/worktree"
)

// stepObserver is a hand-rolled WorkspaceObserver: it answers the next
// fingerprint of its script on every call.
type stepObserver struct {
	prints []string
	calls  int
	err    error
}

func (o *stepObserver) Observe(dir string) (string, error) {
	if o.err != nil {
		return "", o.err
	}
	i := o.calls
	if i >= len(o.prints) {
		i = len(o.prints) - 1
	}
	o.calls++
	return o.prints[i], nil
}

// TestADelegatedRunThatChangedNothingIsNotApproved covers S1 and S3: the
// verdict of the lenses is not enough to approve a work that left the
// workspace as it found it.
func TestADelegatedRunThatChangedNothingIsNotApproved(t *testing.T) {
	cases := []struct {
		name       string
		observer   *stepObserver
		wantState  state.State
		wantReason string
	}{
		{"nothing changed", &stepObserver{prints: []string{"a", "a"}}, state.StateEscalated, worktree.EscalationEmptyChange},
		{"the workspace changed", &stepObserver{prints: []string{"a", "b"}}, state.StateApproved, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			worker := &scriptedProvider{name: "mock", resp: []runner.ProviderResponse{{Output: "the work", DurationMs: 10}}}
			clean := runner.ProviderResponse{Output: "the review", DurationMs: 10}
			reviewer := &scriptedProvider{name: "mock", resp: []runner.ProviderResponse{clean, clean, clean, clean, clean}}
			req := delegatedRequest(worker, reviewer, newMemorySink(), &delegatedMaterializer{})
			req.WorkspaceDir = "/ws"
			req.Observer = tc.observer

			res, err := runner.NewRunFlowService().RunDelegated(context.Background(), req)
			if err != nil {
				t.Fatalf("RunDelegated: %v", err)
			}
			if res.TerminalState != tc.wantState {
				t.Fatalf("state = %s, want %s", res.TerminalState, tc.wantState)
			}
			if res.EscalationReason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", res.EscalationReason, tc.wantReason)
			}
		})
	}
}

// TestADelegatedRunWithoutObserverKeepsItsVerdict: the guard is opt-in.
func TestADelegatedRunWithoutObserverKeepsItsVerdict(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []runner.ProviderResponse{{Output: "the work", DurationMs: 10}}}
	clean := runner.ProviderResponse{Output: "the review", DurationMs: 10}
	reviewer := &scriptedProvider{name: "mock", resp: []runner.ProviderResponse{clean, clean, clean, clean, clean}}
	res, err := runner.NewRunFlowService().RunDelegated(context.Background(), delegatedRequest(worker, reviewer, newMemorySink(), &delegatedMaterializer{}))
	if err != nil || res.TerminalState != state.StateApproved {
		t.Fatalf("state = %v, err = %v; want approved", res.TerminalState, err)
	}
}

// TestDescribeChange covers S2: two observations become the list of files the
// work touched.
func TestDescribeChange(t *testing.T) {
	cases := []struct{ name, before, after, want string }{
		{"nothing", "a|1|1", "a|1|1", ""},
		{"added", "a|1|1", "a|1|1\nb|2|2", "added b"},
		{"modified", "a|1|1", "a|9|1", "modified a"},
		{"deleted", "a|1|1\nb|2|2", "a|1|1", "deleted b"},
		{"mixed", "a|1|1\nb|2|2", "a|5|1\nc|3|3", "added c\ndeleted b\nmodified a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := worktree.DescribeChange(tc.before, tc.after); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestTheLensesReceiveTheChangeOfTheWorkspace covers S2: every lens is given
// the path of the file that lists what the work really changed.
func TestTheLensesReceiveTheChangeOfTheWorkspace(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []runner.ProviderResponse{{Output: "the work", DurationMs: 10}}}
	clean := runner.ProviderResponse{Output: "the review", DurationMs: 10}
	reviewer := &scriptedProvider{name: "mock", resp: []runner.ProviderResponse{clean, clean, clean, clean, clean}}
	req := delegatedRequest(worker, reviewer, newMemorySink(), &delegatedMaterializer{})
	req.WorkspaceDir = "/ws"
	req.ReviewPromptTemplate = "Review {{work}}; changes at {{change}}."
	req.Observer = &stepObserver{prints: []string{"a|1|1", "a|1|1\nb|2|2"}}

	if _, err := runner.NewRunFlowService().RunDelegated(context.Background(), req); err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if len(reviewer.requests) != 5 {
		t.Fatalf("lens requests = %d, want 5", len(reviewer.requests))
	}
	for i, r := range reviewer.requests {
		if !strings.Contains(r.Prompt, "/tmp/change-") || strings.Contains(r.Prompt, "{{change}}") {
			t.Errorf("lens %d prompt does not carry the change path: %q", i, r.Prompt)
		}
	}
}
