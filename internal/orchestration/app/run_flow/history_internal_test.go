package run_flow

import (
	"context"
	"strings"
	"testing"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// historyLineage is a lineage with a task and sealed steps of the given kinds.
func historyLineage(t *testing.T, kinds ...orchestration.StepKind) *orchestration.Lineage {
	t.Helper()
	lineage := orchestration.NewLineage("lin_history", "history-flow", "the persisted task")
	ref := orchestration.ProviderRef{Name: "a", Provider: "claude", Model: "sonnet-4"}
	for i, kind := range kinds {
		parent := ""
		if last := lineage.Last(); last != nil {
			parent = last.StepID
		}
		output := "output-" + string(rune('0'+i))
		step := BuildStepRecord(lineage.ID, "st_"+string(rune('a'+i)), parent, i, kind, "", &ref, "input", ProviderResponse{Output: output}, time.Now(), nil)
		if err := lineage.AppendStep(step); err != nil {
			t.Fatalf("append step %d: %v", i, err)
		}
	}
	return lineage
}

// TestBoundHistoryCountsTokens proves the bound is a token budget, not a count
// of messages: many short turns fit, one huge turn does not.
func TestBoundHistoryCountsTokens(t *testing.T) {
	short := make([]Turn, 40)
	for i := range short {
		short[i] = Turn{ID: "t", Role: "user", Content: "hola"}
	}
	if got := BoundHistory(short, 100000); len(got) != 40 {
		t.Fatalf("bound kept %d short turns, want all 40", len(got))
	}
	big := []Turn{
		{ID: "old", Role: "assistant", Content: strings.Repeat("palabra ", 20000)},
		{ID: "new", Role: "assistant", Content: "reciente"},
	}
	if got := BoundHistory(big, 10); len(got) != 1 || got[0].ID != "new" {
		t.Fatalf("bound = %#v, want only the most recent turn", got)
	}
}

// TestProjectHistoryKeepsIdentity proves a replayed turn carries the persisted
// step id, role and sequence, and that a request nobody persisted is degraded
// instead of paraphrased.
func TestProjectHistoryKeepsIdentity(t *testing.T) {
	lineage := historyLineage(t, orchestration.StepKindImplementer, orchestration.StepKindImplementer)
	projection := projectHistory(lineage)

	if len(projection.Turns) != 3 {
		t.Fatalf("turns = %#v", projection.Turns)
	}
	if first := projection.Turns[0]; first.Role != "user" || first.Content != lineage.Task {
		t.Fatalf("first turn = %#v, want the persisted task", first)
	}
	if second := projection.Turns[1]; second.ID != "st_a" || second.Role != "assistant" || second.Sequence != 0 {
		t.Fatalf("second turn = %#v, want the sealed step identity", second)
	}
	if len(projection.Degraded) != 1 || projection.Degraded[0] != "st_b" {
		t.Fatalf("degraded = %#v, want the step whose request was not persisted", projection.Degraded)
	}
	for _, turn := range projection.Turns {
		if strings.Contains(turn.Content, "Continue the work") {
			t.Fatalf("the replay invented a request: %#v", turn)
		}
	}
}

// TestProjectHistoryUsesPersistedPlannerFeedback proves the planner replay uses
// the feedback the lineage stored, and degrades a revision without one.
func TestProjectHistoryUsesPersistedPlannerFeedback(t *testing.T) {
	lineage := historyLineage(t, orchestration.StepKindPlanner, orchestration.StepKindPlanner)
	lineage.RecordPlanRevision("st_a", "h1", "session-1")
	lineage.RecordPlanRevision("st_b", "h2", "session-2")
	lineage.PlanRevisions[1].Feedback = "the persisted feedback"

	projection := projectHistory(lineage)
	var requests []string
	for _, turn := range projection.Turns {
		if turn.Role == "user" {
			requests = append(requests, turn.Content)
		}
	}
	if len(requests) != 2 || requests[0] != lineage.Task || requests[1] != "the persisted feedback" {
		t.Fatalf("requests = %#v", requests)
	}
	if len(projection.Degraded) != 0 {
		t.Fatalf("degraded = %#v, want none: both requests were persisted", projection.Degraded)
	}
	for _, turn := range projection.Turns {
		if turn.Role == "assistant" && !turn.Formal {
			t.Fatalf("a plan turn lost its formal marker: %#v", turn)
		}
	}

	lineage.PlanRevisions[1].Feedback = ""
	if projection = projectHistory(lineage); len(projection.Degraded) != 1 || projection.Degraded[0] != "st_b" {
		t.Fatalf("degraded = %#v, want the revision without a persisted request", projection.Degraded)
	}
}

// TestChooseSessionPathIsTheOnlyDecision pins the one decision every route
// makes: resume when the adapter declares it, replay when it does not.
func TestChooseSessionPathIsTheOnlyDecision(t *testing.T) {
	history := []Turn{{ID: "t1", Role: "user", Content: "hola"}}
	withSession := &capabilityProvider{set: ProviderCapabilitySet{SessionContinuity: true}}
	if path := ChooseSessionPath(withSession, "session-1", history); path.SessionID != "session-1" || len(path.History) != 0 {
		t.Fatalf("path with continuity = %#v", path)
	}
	if path := ChooseSessionPath(&capabilityProvider{}, "session-1", history); path.SessionID != "" || len(path.History) != 1 {
		t.Fatalf("path without continuity = %#v", path)
	}
}

// capabilityProvider declares a fixed capability set.
type capabilityProvider struct{ set ProviderCapabilitySet }

func (p *capabilityProvider) Name() string { return "declared" }
func (p *capabilityProvider) Complete(context.Context, ProviderRequest) (ProviderResponse, error) {
	return ProviderResponse{}, nil
}
func (p *capabilityProvider) CountChangedLines(string, string) int        { return 0 }
func (p *capabilityProvider) ProviderCapabilities() ProviderCapabilitySet { return p.set }
