package run_flow_test

import (
	"context"
	"strings"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// The re-review exists because a reviewer that failed leaves a lineage with
// the work done and the review missing. These tests cover the three shapes
// that decide the outcome: a review that passes, a lineage with no work to
// review, and a review that finds something critical.

// countingSink counts the writes the use case makes, so a test can prove the
// lineage was persisted and not only mutated in memory.
type countingSink struct {
	*memorySink
	saves int
}

func (s *countingSink) Save(ctx context.Context, l *orchestration.Lineage) error {
	s.saves++
	return s.memorySink.Save(ctx, l)
}

// recordingEvents keeps every event the use case emits.
type recordingEvents struct {
	events []run_flow.Event
}

func (r *recordingEvents) Emit(e run_flow.Event) {
	r.events = append(r.events, e)
}

// lineageWithWork returns a lineage that carries an implementer step and
// nothing else: the shape of a lineage whose reviewer never ran.
func lineageWithWork(t *testing.T) *orchestration.Lineage {
	t.Helper()
	lineage := orchestration.NewLineage("lin123", "flow", "add a /ping endpoint")
	step := &orchestration.StepRecord{
		Schema:    orchestration.SchemaStepRecord,
		StepID:    "s_impl",
		LineageID: lineage.ID,
		Sequence:  0,
		Kind:      orchestration.StepKindImplementer,
		Provider:  "mock",
		Model:     "none",
		Output:    "the diff of the work",
	}
	if err := lineage.AppendStep(step); err != nil {
		t.Fatalf("append implementer step: %v", err)
	}
	return lineage
}

// cleanReview is the answer of a reviewer that found nothing.
func cleanReview() run_flow.ProviderResponse {
	return run_flow.ProviderResponse{Output: "[]", DurationMs: 5}
}

// TestReviewLineage_SuccessApproved covers the happy path of the re-review:
// the lenses run over the work the implementer left, the lineage is approved
// and the result is persisted.
func TestReviewLineage_SuccessApproved(t *testing.T) {
	lineage := lineageWithWork(t)
	sink := &countingSink{memorySink: newMemorySink()}
	if err := sink.Save(context.Background(), lineage); err != nil {
		t.Fatalf("save the lineage: %v", err)
	}

	provider := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		cleanReview(), cleanReview(), cleanReview(), cleanReview(), cleanReview(),
	}}

	res, err := run_flow.NewService().ReviewLineage(context.Background(), run_flow.ReviewLineageRequest{
		Lineage:     lineage,
		Sink:        sink,
		Provider:    provider,
		ProviderRef: orchestration.ProviderRef{Name: "reviewer", Provider: "mock", Model: "none"},
	})
	if err != nil {
		t.Fatalf("ReviewLineage: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q want approved", res.TerminalState)
	}
	if res.Lineage.State != sdomain.StateApproved {
		t.Fatalf("the lineage state = %q want approved", res.Lineage.State)
	}

	// The work of the implementer is still there, untouched, and the review
	// sits after it.
	steps := res.Lineage.StepsList()
	if len(steps) != 6 {
		t.Fatalf("the lineage holds %d steps, want the implementer plus five lenses", len(steps))
	}
	if steps[0].Kind != orchestration.StepKindImplementer {
		t.Errorf("the first step is %q, want the implementer", steps[0].Kind)
	}
	for i, step := range steps[1:] {
		if step.Kind != orchestration.StepKindLens {
			t.Errorf("the step %d is %q, want a lens", i+1, step.Kind)
		}
	}
	if steps[1].ParentStepID != steps[0].StepID {
		t.Errorf("the first lens hangs from %q, want %q", steps[1].ParentStepID, steps[0].StepID)
	}
	if steps[1].Sequence != 1 {
		t.Errorf("the first lens has sequence %d, want 1", steps[1].Sequence)
	}

	// One review pass is one consolidated lens result.
	results := res.Lineage.LensResultsList()
	if len(results) != 1 {
		t.Fatalf("the lineage holds %d lens results, want one per review pass", len(results))
	}
	if len(results[0].Findings) != 0 {
		t.Errorf("the review found %d findings, want none", len(results[0].Findings))
	}

	if provider.CallCount() != 5 {
		t.Errorf("the reviewer ran %d times, want the five standard lenses", provider.CallCount())
	}
	if sink.saves < 2 {
		t.Errorf("the lineage was saved %d times, want it persisted after the review", sink.saves)
	}
	if err := res.Receipt.Validate(); err != nil {
		t.Errorf("the receipt does not validate: %v", err)
	}
	if res.Receipt.TerminalState != sdomain.StateApproved {
		t.Errorf("the receipt terminal state = %q want approved", res.Receipt.TerminalState)
	}
}

// TestReviewLineage_FailsWithoutImplementer covers the lineage that has no
// work to review: there is nothing for a lens to look at, and a review that
// invents a verdict out of nothing is worse than no verdict.
func TestReviewLineage_FailsWithoutImplementer(t *testing.T) {
	lineage := orchestration.NewLineage("lin404", "flow", "a task nobody implemented")
	step := &orchestration.StepRecord{
		Schema:    orchestration.SchemaStepRecord,
		StepID:    "s_plan",
		LineageID: lineage.ID,
		Sequence:  0,
		Kind:      orchestration.StepKindOrchestrator,
		Provider:  "mock",
		Model:     "none",
		Output:    "the plan",
	}
	if err := lineage.AppendStep(step); err != nil {
		t.Fatalf("append orchestrator step: %v", err)
	}
	sink := &countingSink{memorySink: newMemorySink()}
	provider := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{cleanReview()}}

	_, err := run_flow.NewService().ReviewLineage(context.Background(), run_flow.ReviewLineageRequest{
		Lineage:     lineage,
		Sink:        sink,
		Provider:    provider,
		ProviderRef: orchestration.ProviderRef{Name: "reviewer", Provider: "mock", Model: "none"},
	})
	if err == nil {
		t.Fatal("expected the lineage without an implementer step to be refused")
	}
	if !strings.Contains(err.Error(), "has no implementer step to review") {
		t.Errorf("the error does not explain the absence: %v", err)
	}
	if provider.CallCount() != 0 {
		t.Errorf("the reviewer ran %d times, want no review of a lineage without work", provider.CallCount())
	}
	if len(lineage.StepsList()) != 1 {
		t.Errorf("the lineage holds %d steps, want the original one untouched", len(lineage.StepsList()))
	}
}

// TestReviewLineage_EscalatesOnCriticalFindings covers the review that finds
// something it cannot let pass: the lineage escalates and the finding stays
// in the record.
func TestReviewLineage_EscalatesOnCriticalFindings(t *testing.T) {
	lineage := lineageWithWork(t)
	sink := &countingSink{memorySink: newMemorySink()}
	critical := findingWithoutLens(t, "internal/api/ping.go:42", orchestration.SeverityCritical,
		"the endpoint answers 200 when the service is down")
	provider := &scriptedProvider{
		name: "mock",
		resp: []run_flow.ProviderResponse{
			cleanReview(), cleanReview(), cleanReview(), cleanReview(), cleanReview(),
		},
		findings: [][]orchestration.Finding{{critical}, nil, nil, nil, nil},
	}

	res, err := run_flow.NewService().ReviewLineage(context.Background(), run_flow.ReviewLineageRequest{
		Lineage:     lineage,
		Sink:        sink,
		Provider:    provider,
		ProviderRef: orchestration.ProviderRef{Name: "reviewer", Provider: "mock", Model: "none"},
	})
	if err != nil {
		t.Fatalf("ReviewLineage: %v", err)
	}
	if res.TerminalState != sdomain.StateEscalated {
		t.Fatalf("terminal = %q want escalated", res.TerminalState)
	}

	results := res.Lineage.LensResultsList()
	if len(results) != 1 {
		t.Fatalf("the lineage holds %d lens results, want one per review pass", len(results))
	}
	if len(results[0].Findings) != 1 {
		t.Fatalf("the review holds %d findings, want the critical one", len(results[0].Findings))
	}
	if results[0].Findings[0].Severity != orchestration.SeverityCritical {
		t.Errorf("the finding severity = %q want critical", results[0].Findings[0].Severity)
	}
	if err := res.Receipt.Validate(); err != nil {
		t.Errorf("the receipt does not validate: %v", err)
	}
	if res.Receipt.TerminalState != sdomain.StateEscalated {
		t.Errorf("the receipt terminal state = %q want escalated", res.Receipt.TerminalState)
	}
}

// TestReviewLineage_EscalatesWhenTheFindingsNeedACorrection covers the
// findings a correction cycle would fix. The re-review does not correct: it
// reports, and the work waits for a human, so the lineage escalates with the
// findings on record.
func TestReviewLineage_EscalatesWhenTheFindingsNeedACorrection(t *testing.T) {
	lineage := lineageWithWork(t)
	sink := &countingSink{memorySink: newMemorySink()}
	major := findingWithoutLens(t, "internal/api/ping.go:10", orchestration.SeverityMajor,
		"the handler does not check the error of the store")
	provider := &scriptedProvider{
		name:     "mock",
		resp:     []run_flow.ProviderResponse{cleanReview(), cleanReview(), cleanReview(), cleanReview(), cleanReview()},
		findings: [][]orchestration.Finding{nil, nil, {major}, nil, nil},
	}

	res, err := run_flow.NewService().ReviewLineage(context.Background(), run_flow.ReviewLineageRequest{
		Lineage:     lineage,
		Sink:        sink,
		Provider:    provider,
		ProviderRef: orchestration.ProviderRef{Name: "reviewer", Provider: "mock", Model: "none"},
	})
	if err != nil {
		t.Fatalf("ReviewLineage: %v", err)
	}
	if res.TerminalState != sdomain.StateEscalated {
		t.Fatalf("terminal = %q want escalated", res.TerminalState)
	}
	if !res.NeedsCorrection {
		t.Error("the result does not report that the findings ask for a correction")
	}
	if len(res.Lenses) != 5 {
		t.Fatalf("the result holds %d lens summaries, want one per lens", len(res.Lenses))
	}
	var majors int
	for _, lens := range res.Lenses {
		majors += lens.Major
	}
	if majors != 1 {
		t.Errorf("the summaries count %d major findings, want 1", majors)
	}
}

// TestReviewLineage_ReusesTheLensesOfThePreviousReview covers the lineage
// that was already reviewed once: the re-review runs the lenses the lineage
// declared, not the standard set.
func TestReviewLineage_ReusesTheLensesOfThePreviousReview(t *testing.T) {
	lineage := lineageWithWork(t)
	// A lineage that already ran a review declares the lenses it ran.
	lineage.RegisterLenses([]orchestration.Lens{orchestration.LensSpecsContract})
	if err := lineage.AppendStep(&orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       "s_lens1",
		LineageID:    lineage.ID,
		ParentStepID: "s_impl",
		Sequence:     1,
		Kind:         orchestration.StepKindLens,
		Lens:         orchestration.LensSpecsContract,
		Provider:     "mock",
		Model:        "none",
		Output:       "[]",
	}); err != nil {
		t.Fatalf("append lens step: %v", err)
	}
	sink := &countingSink{memorySink: newMemorySink()}
	provider := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		cleanReview(), cleanReview(),
	}}

	res, err := run_flow.NewService().ReviewLineage(context.Background(), run_flow.ReviewLineageRequest{
		Lineage:     lineage,
		Sink:        sink,
		Provider:    provider,
		ProviderRef: orchestration.ProviderRef{Name: "reviewer", Provider: "mock", Model: "none"},
	})
	if err != nil {
		t.Fatalf("ReviewLineage: %v", err)
	}
	if provider.CallCount() != 1 {
		t.Fatalf("the reviewer ran %d times, want the single lens of the previous review", provider.CallCount())
	}
	if len(res.Lenses) != 1 || res.Lenses[0].Lens != orchestration.LensSpecsContract {
		t.Fatalf("the review ran %v, want the specs-contract lens alone", res.Lenses)
	}
}

// TestReviewLineage_InvalidatesWhenTheReviewerFails covers the reviewer that
// cannot answer: the lineage is invalidated and the failure is returned, so a
// broken review never reads as a passed one.
func TestReviewLineage_InvalidatesWhenTheReviewerFails(t *testing.T) {
	lineage := lineageWithWork(t)
	sink := &countingSink{memorySink: newMemorySink()}
	// A provider with no scripted answer stops with a reason instead of
	// answering.
	provider := &scriptedProvider{name: "mock"}

	_, err := run_flow.NewService().ReviewLineage(context.Background(), run_flow.ReviewLineageRequest{
		Lineage:     lineage,
		Sink:        sink,
		Provider:    provider,
		ProviderRef: orchestration.ProviderRef{Name: "reviewer", Provider: "mock", Model: "none"},
	})
	if err == nil {
		t.Fatal("expected the failure of the reviewer to be reported")
	}
	if lineage.State != sdomain.StateInvalidated {
		t.Errorf("the lineage state = %q want invalidated", lineage.State)
	}
	if lineage.Status != orchestration.StatusInvalidated {
		t.Errorf("the lineage status = %q want invalidated", lineage.Status)
	}
}

// TestReviewLineage_EmitsEvents covers the progress stream: every lens
// announces its start and its end.
func TestReviewLineage_EmitsEvents(t *testing.T) {
	lineage := lineageWithWork(t)
	sink := &countingSink{memorySink: newMemorySink()}
	events := &recordingEvents{}
	provider := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		cleanReview(), cleanReview(), cleanReview(), cleanReview(), cleanReview(),
	}}

	if _, err := run_flow.NewService().ReviewLineage(context.Background(), run_flow.ReviewLineageRequest{
		Lineage:     lineage,
		Sink:        sink,
		Provider:    provider,
		ProviderRef: orchestration.ProviderRef{Name: "reviewer", Provider: "mock", Model: "none"},
		Events:      events,
	}); err != nil {
		t.Fatalf("ReviewLineage: %v", err)
	}

	var starts, ends int
	for _, event := range events.events {
		if event.LineageID != lineage.ID {
			t.Errorf("the event names the lineage %q, want %q", event.LineageID, lineage.ID)
		}
		if event.Step == "terminal" {
			// The terminal event closes the lineage; it is not a lens.
			continue
		}
		if event.State != string(sdomain.StateReviewing) {
			t.Errorf("the event state = %q want reviewing", event.State)
		}
		switch event.Phase {
		case run_flow.EventPhaseStart:
			starts++
		case run_flow.EventPhaseEnd:
			ends++
		}
	}
	if starts != 5 || ends != 5 {
		t.Errorf("the stream holds %d starts and %d ends, want five of each", starts, ends)
	}
}
