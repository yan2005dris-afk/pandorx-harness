package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// The re-review is the command a person reaches for when the reviewer of a
// work failed: the work is already in the lineage, so the command runs the
// lenses alone and leaves the trace of the work where it was.

// seedLineage stores a lineage in the database of the test.
func seedLineage(t *testing.T, db string, lineage *orchdomain.Lineage) {
	t.Helper()
	sink, err := orchsqlite.Open(db)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	defer sink.Close()
	if err := sink.Save(context.Background(), lineage); err != nil {
		t.Fatalf("save the lineage: %v", err)
	}
}

// lineageWithWork returns a lineage that carries the work of an implementer
// and no review: the shape of a lineage whose reviewer never answered.
func lineageWithWork(t *testing.T, id string) *orchdomain.Lineage {
	t.Helper()
	lineage := orchdomain.NewLineage(id, "flow", "add a /ping endpoint")
	step := &orchdomain.StepRecord{
		Schema:    orchdomain.SchemaStepRecord,
		StepID:    "s_impl",
		LineageID: lineage.ID,
		Sequence:  0,
		Kind:      orchdomain.StepKindImplementer,
		Provider:  "mock",
		Model:     "none",
		Output:    "the diff of the work",
	}
	if err := lineage.AppendStep(step); err != nil {
		t.Fatalf("append the implementer step: %v", err)
	}
	return lineage
}

// TestTheLineageReviewRunsTheLensesOverAStoredLineage covers the command
// that gives a failed reviewer a second chance: the lenses run, the verdict
// is printed, and the lineage of the work carries the review.
func TestTheLineageReviewRunsTheLensesOverAStoredLineage(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "p.db")
	seedLineage(t, db, lineageWithWork(t, "abc123"))

	out, err := executeCapability(t, "lineage", "review", "abc123", "--db", db, "--provider", "mock")
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if !strings.Contains(out, "terminal_state: approved") {
		t.Errorf("the command did not print the verdict: %s", out)
	}
	// The re-review runs the five native lenses, and the command reports
	// every one of them.
	for _, lens := range orchdomain.NativeLenses() {
		if !strings.Contains(out, "lens: "+string(lens)) {
			t.Errorf("the command did not report the lens %q: %s", lens, out)
		}
	}
	if !strings.Contains(out, "receipt") {
		t.Errorf("the command did not print the receipt of the approved work: %s", out)
	}

	// The lineage of the work carries the review now.
	sink, err := orchsqlite.Open(db)
	if err != nil {
		t.Fatalf("open the store: %v", err)
	}
	defer sink.Close()
	stored, err := sink.Load(context.Background(), "abc123")
	if err != nil {
		t.Fatalf("load the lineage: %v", err)
	}
	if stored == nil {
		t.Fatal("the lineage is not in the store")
	}
	if stored.State != sdomain.StateApproved {
		t.Errorf("the stored state = %q want approved", stored.State)
	}
	steps := stored.StepsList()
	if len(steps) != 6 {
		t.Fatalf("the stored lineage holds %d steps, want the implementer plus five lenses", len(steps))
	}
	if steps[0].Kind != orchdomain.StepKindImplementer {
		t.Errorf("the first step is %q, want the implementer", steps[0].Kind)
	}
	if len(stored.LensResultsList()) != 1 {
		t.Errorf("the stored lineage holds %d lens results, want one per review pass", len(stored.LensResultsList()))
	}
}

// TestTheLineageReviewRefusesALineageThatDoesNotExist covers the id that
// names nothing: there is no work to review, and the command says so.
func TestTheLineageReviewRefusesALineageThatDoesNotExist(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "p.db")

	_, err := executeCapability(t, "lineage", "review", "absent", "--db", db, "--provider", "mock")
	if err == nil {
		t.Fatal("expected the absent lineage to be refused")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("the error does not say the lineage is absent: %v", err)
	}
}

// TestTheLineageReviewRefusesALineageWithoutAnImplementer covers the lineage
// that never had a work to review.
func TestTheLineageReviewRefusesALineageWithoutAnImplementer(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "p.db")
	lineage := orchdomain.NewLineage("planonly", "flow", "a task nobody implemented")
	step := &orchdomain.StepRecord{
		Schema:    orchdomain.SchemaStepRecord,
		StepID:    "s_plan",
		LineageID: lineage.ID,
		Sequence:  0,
		Kind:      orchdomain.StepKindOrchestrator,
		Provider:  "mock",
		Model:     "none",
		Output:    "the plan",
	}
	if err := lineage.AppendStep(step); err != nil {
		t.Fatalf("append the orchestrator step: %v", err)
	}
	seedLineage(t, db, lineage)

	_, err := executeCapability(t, "lineage", "review", "planonly", "--db", db, "--provider", "mock")
	if err == nil {
		t.Fatal("expected the lineage without an implementer step to be refused")
	}
	if !strings.Contains(err.Error(), "has no implementer step to review") {
		t.Errorf("the error does not explain the absence: %v", err)
	}
}

// TestTheLineageReviewRefusesAProviderItCannotRun covers the name the
// command does not know: a review that nobody asked for is worse than a
// refusal, and a typo must not become a review that approves everything.
func TestTheLineageReviewRefusesAProviderItCannotRun(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "p.db")
	seedLineage(t, db, lineageWithWork(t, "abc123"))

	_, err := executeCapability(t, "lineage", "review", "abc123", "--db", db, "--provider", "nonesuch")
	if err == nil {
		t.Fatal("expected the unknown provider to be refused")
	}
	if !strings.Contains(err.Error(), "cannot run a review") {
		t.Errorf("the error does not explain the refusal: %v", err)
	}
}

// TestTheLineageReviewStreamsTheProgressOfTheReview covers the flag that
// shows the review as it happens.
func TestTheLineageReviewStreamsTheProgressOfTheReview(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "p.db")
	seedLineage(t, db, lineageWithWork(t, "streamed"))

	out, err := executeCapability(t, "lineage", "review", "streamed", "--db", db, "--provider", "mock", "--events")
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	// The stream announces the lenses of the re-review: the five native ones.
	for _, lens := range orchdomain.NativeLenses() {
		want := "event lineage=streamed step=" + string(lens) + " state=reviewing phase=start"
		if !strings.Contains(out, want) {
			t.Errorf("the stream does not announce the lens %q: %s", lens, out)
		}
	}
	if !strings.Contains(out, "phase=end") {
		t.Errorf("the stream does not close the lens: %s", out)
	}
}
