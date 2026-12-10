package report

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/verify"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// fakeStore is the hand-rolled store the tests use: it records what the
// service asked of it, so a test can prove that a rejected artifact never
// reached it.
type fakeStore struct {
	saved     []orchestration.Artifact
	refs      []orchestration.ArtifactRef
	boards    [][]orchestration.BoardEntry
	tasks     map[string]string
	taskErr   error
	saveCalls int
	listCalls int
	boardCall int
	saveErr   error
	listErr   error
	boardErr  error
}

func (f *fakeStore) SaveArtifact(_ context.Context, a orchestration.Artifact) (string, error) {
	f.saveCalls++
	if f.saveErr != nil {
		return "", f.saveErr
	}
	f.saved = append(f.saved, a)
	return "/tree/" + orchestration.Slug(a.WorkItem) + "/" + a.Stage.FileName(), nil
}

func (f *fakeStore) ListArtifacts(_ context.Context) ([]orchestration.ArtifactRef, error) {
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.refs, nil
}

func (f *fakeStore) SaveTask(_ context.Context, slug, content string) (string, error) {
	path := "/tree/tasks/" + slug + ".md"
	if f.taskErr != nil {
		return "", f.taskErr
	}
	if f.tasks == nil {
		f.tasks = map[string]string{}
	}
	if _, exists := f.tasks[slug]; exists {
		return path, nil
	}
	f.tasks[slug] = content
	return path, nil
}

func TestSaveLineageCreatesTaskSpecWhenMissing(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	lineage := orchestration.NewLineage("lin-1", "claude-flow", "add a ping endpoint")
	plan := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, orchestration.Lens(""), "the plan of the work")
	if err := lineage.AppendStep(plan); err != nil {
		t.Fatalf("append the plan: %v", err)
	}

	paths, err := svc.SaveLineage(context.Background(), lineage)
	if err != nil {
		t.Fatalf("SaveLineage: %v", err)
	}

	content, ok := store.tasks["add-a-ping-endpoint"]
	if !ok {
		t.Fatalf("the task spec was not materialized: %v", store.tasks)
	}
	for _, want := range []string{
		"# Tarea — add a ping endpoint",
		"Objective: add a ping endpoint",
		"Branch: feat/add-a-ping-endpoint",
		"the plan of the work",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("the task spec does not carry %q:\n%s", want, content)
		}
	}

	foundTask := false
	for _, p := range paths {
		if strings.HasSuffix(p, "/tasks/add-a-ping-endpoint.md") {
			foundTask = true
		}
	}
	if !foundTask {
		t.Fatalf("the task path is not in the returned paths: %v", paths)
	}
}

func TestSaveLineagePreservesExistingTaskSpec(t *testing.T) {
	store := &fakeStore{tasks: map[string]string{
		"add-a-ping-endpoint": "hand-written content",
	}}
	svc := NewService(store)

	lineage := orchestration.NewLineage("lin-1", "claude-flow", "add a ping endpoint")
	plan := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, orchestration.Lens(""), "the plan of the work")
	if err := lineage.AppendStep(plan); err != nil {
		t.Fatalf("append the plan: %v", err)
	}

	if _, err := svc.SaveLineage(context.Background(), lineage); err != nil {
		t.Fatalf("SaveLineage: %v", err)
	}
	if got := store.tasks["add-a-ping-endpoint"]; got != "hand-written content" {
		t.Fatalf("the existing task spec was modified: %q", got)
	}
}

func TestSaveLineageToleratesTaskSpecFailure(t *testing.T) {
	store := &fakeStore{taskErr: fmt.Errorf("disk full")}
	svc := NewService(store)

	lineage := orchestration.NewLineage("lin-1", "claude-flow", "add a ping endpoint")
	plan := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, orchestration.Lens(""), "the plan of the work")
	if err := lineage.AppendStep(plan); err != nil {
		t.Fatalf("append the plan: %v", err)
	}

	paths, err := svc.SaveLineage(context.Background(), lineage)
	if err != nil {
		t.Fatalf("SaveLineage: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("the plan artifact was not written when the task spec failed")
	}
	planFound := false
	for _, p := range paths {
		if strings.HasSuffix(p, "/plan.md") {
			planFound = true
		}
	}
	if !planFound {
		t.Fatalf("the plan path is missing from %v", paths)
	}
}

func TestRenderIsPureAndComplete(t *testing.T) {
	a := orchestration.Artifact{
		WorkItem: "add a ping endpoint",
		Stage:    orchestration.ArtifactStagePlan,
		Title:    "claude-flow",
		Body:     "the plan of the work",
		Meta: []orchestration.ArtifactMeta{
			{Key: "provider", Value: "claude"},
			{Key: "model", Value: "claude-opus"},
		},
	}

	first := Render(a)
	second := Render(a)
	if first != second {
		t.Fatalf("the render is not pure:\n%s\n---\n%s", first, second)
	}

	for _, want := range []string{
		"# claude-flow",
		"add a ping endpoint",
		string(orchestration.ArtifactStagePlan),
		"- provider: claude",
		"- model: claude-opus",
		"## Contenido",
		a.Body,
	} {
		if !strings.Contains(first, want) {
			t.Fatalf("the render does not carry %q:\n%s", want, first)
		}
	}
}

func TestRenderKeepsTheBodyVerbatim(t *testing.T) {
	body := "line one\nline two\n"
	a := orchestration.Artifact{
		WorkItem: "add a ping endpoint",
		Stage:    orchestration.ArtifactStageApply,
		Title:    "Aplicación",
		Body:     body,
	}
	if !strings.Contains(Render(a), body) {
		t.Fatalf("the body was not written verbatim:\n%s", Render(a))
	}
}

func TestSaveRejectsAnInvalidArtifactBeforeDelegating(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	_, err := svc.Save(context.Background(), orchestration.Artifact{
		WorkItem: "add a ping endpoint",
		Stage:    orchestration.ArtifactStagePlan,
		Title:    "",
		Body:     "the plan of the work",
	})
	if err == nil {
		t.Fatal("expected the artifact to be rejected")
	}
	if !strings.Contains(err.Error(), "title is required") {
		t.Fatalf("error %q does not name the missing title", err.Error())
	}
	if store.saveCalls != 0 || store.listCalls != 0 || store.boardCall != 0 {
		t.Fatalf("the store was touched: save=%d list=%d board=%d",
			store.saveCalls, store.listCalls, store.boardCall)
	}
	if len(store.saved) != 0 {
		t.Fatalf("the store holds %d artifacts, want none", len(store.saved))
	}
}

func TestSaveWritesTheArtifactWithoutWritingABoard(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	path, err := svc.Save(context.Background(), orchestration.Artifact{
		WorkItem: "add a ping endpoint",
		Stage:    orchestration.ArtifactStagePlan,
		Title:    "claude-flow",
		Body:     "the plan of the work",
	})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if path != "/tree/add-a-ping-endpoint/plan.md" {
		t.Fatalf("path = %q", path)
	}
	if store.saveCalls != 1 {
		t.Fatalf("the store was asked to save %d times, want 1", store.saveCalls)
	}
	if store.boardCall != 0 {
		t.Fatalf("the board was written %d times, want 0 (board.md is retired)", store.boardCall)
	}
	if len(store.saved) != 1 {
		t.Fatalf("the store holds %d artifacts, want 1", len(store.saved))
	}
	saved := store.saved[0]
	if saved.UpdatedAt.IsZero() {
		t.Fatal("the artifact was written without a moment of the write")
	}
	if !hasMeta(saved.Meta, "actualizado") {
		t.Fatalf("the artifact does not say when it was written: %+v", saved.Meta)
	}
}

func TestBoardFoldsTheArtifactsIntoOneEntryPerWorkItem(t *testing.T) {
	store := &fakeStore{
		refs: []orchestration.ArtifactRef{
			{WorkItem: "add a ping endpoint", Slug: "add-a-ping-endpoint", Stage: orchestration.ArtifactStageApply},
			{WorkItem: "add a ping endpoint", Slug: "add-a-ping-endpoint", Stage: orchestration.ArtifactStagePlan},
			{WorkItem: "write the docs", Slug: "write-the-docs", Stage: orchestration.ArtifactStageReview},
		},
	}
	svc := NewService(store)

	entries, err := svc.Board(context.Background())
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("the board holds %d entries, want 2", len(entries))
	}
	if entries[0].WorkItem != "add a ping endpoint" {
		t.Fatalf("the board is not sorted by work item: %+v", entries)
	}
	if entries[0].Slug != "add-a-ping-endpoint" {
		t.Fatalf("slug = %q", entries[0].Slug)
	}
	if len(entries[0].Stages) != 2 ||
		entries[0].Stages[0] != orchestration.ArtifactStagePlan ||
		entries[0].Stages[1] != orchestration.ArtifactStageApply {
		t.Fatalf("stages = %v, want the plan before the apply", entries[0].Stages)
	}
}

func TestSaveLineageDerivesTheStagesFromTheSteps(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	lineage := orchestration.NewLineage("lin-1", "claude-flow", "add a ping endpoint")
	lineage.RegisterLenses([]orchestration.Lens{orchestration.LensSpecsContract, orchestration.LensSecurityResilience})

	plan := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, orchestration.Lens(""), "the plan of the work")
	implement := mkStep(t, lineage, plan.StepID, 1, orchestration.StepKindImplementer, orchestration.Lens(""), "the code")
	correction := mkStep(t, lineage, implement.StepID, 2, orchestration.StepKindCorrection, orchestration.Lens(""), "the corrected code")
	risk := mkStep(t, lineage, correction.StepID, 3, orchestration.StepKindLens, orchestration.LensSpecsContract, "the specs-contract review")
	resilience := mkStep(t, lineage, risk.StepID, 4, orchestration.StepKindLens, orchestration.LensSecurityResilience, "the security-resilience review")
	for _, s := range []*orchestration.StepRecord{plan, implement, correction, risk, resilience} {
		if err := lineage.AppendStep(s); err != nil {
			t.Fatalf("append %s: %v", s.Kind, err)
		}
	}

	paths, err := svc.SaveLineage(context.Background(), lineage)
	if err != nil {
		t.Fatalf("SaveLineage: %v", err)
	}
	// H-9: plan and tasks/<slug>.md are materialized together, plus
	// apply and review.
	if len(paths) != 4 {
		t.Fatalf("wrote %d artifacts, want 4 (plan + task + apply + review): %v", len(paths), paths)
	}
	if len(store.saved) != 3 {
		t.Fatalf("the store holds %d artifacts, want 3", len(store.saved))
	}

	planArtifact := store.saved[0]
	if planArtifact.Stage != orchestration.ArtifactStagePlan {
		t.Fatalf("stage = %q, want the plan", planArtifact.Stage)
	}
	if planArtifact.Title != "claude-flow" {
		t.Fatalf("the title of the plan is %q, want the name of the flow", planArtifact.Title)
	}
	if planArtifact.WorkItem != "add a ping endpoint" {
		t.Fatalf("the work item is %q, want the task of the lineage", planArtifact.WorkItem)
	}
	if planArtifact.Body != "the plan of the work" {
		t.Fatalf("the body of the plan is %q", planArtifact.Body)
	}

	applyArtifact := store.saved[1]
	if applyArtifact.Stage != orchestration.ArtifactStageApply {
		t.Fatalf("stage = %q, want the apply", applyArtifact.Stage)
	}
	if applyArtifact.Body != "the corrected code" {
		t.Fatalf("the body of the apply is %q, want the last correction", applyArtifact.Body)
	}

	reviewArtifact := store.saved[2]
	if reviewArtifact.Stage != orchestration.ArtifactStageReview {
		t.Fatalf("stage = %q, want the review", reviewArtifact.Stage)
	}
	if !strings.Contains(reviewArtifact.Body, "the specs-contract review") ||
		!strings.Contains(reviewArtifact.Body, "the security-resilience review") {
		t.Fatalf("the review does not carry every lens: %q", reviewArtifact.Body)
	}

	for _, key := range []string{"provider", "model", "tokens_in", "tokens_out", "cost_usd", "duration_ms", "step_id"} {
		if !hasMeta(planArtifact.Meta, key) {
			t.Fatalf("the provenance of the step is missing %q: %+v", key, planArtifact.Meta)
		}
	}
	if !hasMeta(reviewArtifact.Meta, "lens") {
		t.Fatalf("the review does not name the lenses: %+v", reviewArtifact.Meta)
	}
}

func TestSaveLineageUsesPlannerOutputAsPlanArtifact(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)
	lineage := orchestration.NewLineage("lin-planner", "pdd", "add feature")
	orchestrator := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, "", "coordination notes")
	planner := mkStep(t, lineage, orchestrator.StepID, 1, orchestration.StepKindPlanner, "", "approved-plan candidate")
	if err := lineage.AppendStep(orchestrator); err != nil {
		t.Fatal(err)
	}
	if err := lineage.AppendStep(planner); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SaveLineage(context.Background(), lineage); err != nil {
		t.Fatalf("SaveLineage: %v", err)
	}
	if len(store.saved) != 1 || store.saved[0].Body != "approved-plan candidate" {
		t.Fatalf("plan artifact = %#v", store.saved)
	}
}

func TestSaveLineageWritesOnlyTheStagesThatRan(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	lineage := orchestration.NewLineage("lin-1", "claude-flow", "add a ping endpoint")
	plan := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, orchestration.Lens(""), "the plan of the work")
	if err := lineage.AppendStep(plan); err != nil {
		t.Fatalf("append the plan: %v", err)
	}

	paths, err := svc.SaveLineage(context.Background(), lineage)
	if err != nil {
		t.Fatalf("SaveLineage: %v", err)
	}
	// H-9: only the stages that ran are written as artifacts, but the
	// planner also materializes the task spec next to the plan.
	if len(paths) != 2 {
		t.Fatalf("wrote %d artifacts, want only the plan and its task spec: %v", len(paths), paths)
	}
	if store.saved[0].Stage != orchestration.ArtifactStagePlan {
		t.Fatalf("stage = %q, want the plan", store.saved[0].Stage)
	}
}

func TestSaveLineageRefusesALineageWithoutAWorkItem(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	lineage := orchestration.NewLineage("lin-1", "claude-flow", "")
	plan := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, orchestration.Lens(""), "the plan of the work")
	if err := lineage.AppendStep(plan); err != nil {
		t.Fatalf("append the plan: %v", err)
	}

	if _, err := svc.SaveLineage(context.Background(), lineage); err == nil {
		t.Fatal("expected the lineage without a task to be rejected")
	}
	if store.saveCalls != 0 {
		t.Fatalf("the store was asked to save %d times, want none", store.saveCalls)
	}
}

// mkStep builds one step of a lineage, ready to be appended.
func mkStep(t *testing.T, lineage *orchestration.Lineage, parent string, seq int,
	kind orchestration.StepKind, lens orchestration.Lens, output string) *orchestration.StepRecord {
	t.Helper()
	id, err := orchestration.NewStepID()
	if err != nil {
		t.Fatalf("NewStepID: %v", err)
	}
	return &orchestration.StepRecord{
		Schema:       orchestration.SchemaStepRecord,
		StepID:       id,
		LineageID:    lineage.ID,
		ParentStepID: parent,
		Sequence:     seq,
		Kind:         kind,
		Lens:         lens,
		Provider:     "claude",
		Model:        "claude-opus",
		PromptHash:   governance.HashString("prompt"),
		OutputHash:   governance.HashString(output),
		Output:       output,
		TokensIn:     12,
		TokensOut:    34,
		CostUSD:      0.25,
		DurationMs:   99,
		StartedAt:    time.Now().UTC(),
	}
}

// hasMeta reports whether the metadata carries the key.
func hasMeta(meta []orchestration.ArtifactMeta, key string) bool {
	for _, m := range meta {
		if m.Key == key {
			return true
		}
	}
	return false
}

// fakeVerifier is a hand-rolled verify.Resolver for tests.
type fakeVerifier struct {
	steps []verify.VerifyStep
	err   error
}

func (f *fakeVerifier) Resolve(_ context.Context, _ []orchestration.Profile, _ *project.Inspection, _ string) ([]verify.VerifyStep, error) {
	return f.steps, f.err
}

func TestResolveTestRunner(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		verifier verify.Resolver
		profiles []orchestration.Profile
		want     string
	}{
		{
			name:     "no verifier: falls back to default",
			verifier: nil,
			profiles: []orchestration.Profile{{Name: "backend-go"}},
			want:     DefaultTestRunner,
		},
		{
			name:     "no profiles: falls back to default",
			verifier: &fakeVerifier{steps: []verify.VerifyStep{{Name: "test", Command: "npm test"}}},
			profiles: nil,
			want:     DefaultTestRunner,
		},
		{
			name:     "verifier returns error: falls back to default",
			verifier: &fakeVerifier{err: fmt.Errorf("resolver down")},
			profiles: []orchestration.Profile{{Name: "backend-go"}},
			want:     DefaultTestRunner,
		},
		{
			name:     "verifier returns empty steps: falls back to default",
			verifier: &fakeVerifier{steps: []verify.VerifyStep{}},
			profiles: []orchestration.Profile{{Name: "backend-go"}},
			want:     DefaultTestRunner,
		},
		{
			name: "single profile with one command",
			verifier: &fakeVerifier{
				steps: []verify.VerifyStep{
					{Name: "test", Command: "go test ./... -count=1"},
				},
			},
			profiles: []orchestration.Profile{{Name: "backend-go"}},
			want:     "go test ./... -count=1",
		},
		{
			name: "single profile with multiple commands",
			verifier: &fakeVerifier{
				steps: []verify.VerifyStep{
					{Name: "vet", Command: "go vet ./..."},
					{Name: "test", Command: "go test ./... -count=1"},
				},
			},
			profiles: []orchestration.Profile{{Name: "backend-go"}},
			want:     "go vet ./... && go test ./... -count=1",
		},
		{
			name: "profile with directory scoping",
			verifier: &fakeVerifier{
				steps: []verify.VerifyStep{
					{Name: "test", Command: "go test ./...", Dir: "backend"},
				},
			},
			profiles: []orchestration.Profile{{Name: "backend-go"}},
			want:     "(cd backend && go test ./...)",
		},
		{
			name: "multiple profiles with mixed dirs",
			verifier: &fakeVerifier{
				steps: []verify.VerifyStep{
					{Name: "test", Command: "go test ./...", Dir: "backend"},
					{Name: "test", Command: "npm test", Dir: ""},
				},
			},
			profiles: []orchestration.Profile{
				{Name: "backend-go"},
				{Name: "frontend"},
			},
			want: "(cd backend && go test ./...) && npm test",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeStore{}
			svc := NewService(store)
			if tt.verifier != nil {
				svc.WithVerifier(tt.verifier)
			}
			svc.WithProfiles(tt.profiles)
			lineage := orchestration.NewLineage("lin-1", "flow", "task")
			got := svc.resolveTestRunner(context.Background(), lineage)
			if got != tt.want {
				t.Errorf("resolveTestRunner() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSaveLineageTaskSpecCarriesResolvedTestRunner(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store).
		WithVerifier(&fakeVerifier{
			steps: []verify.VerifyStep{
				{Name: "test", Command: "npm run test"},
			},
		}).
		WithProfiles([]orchestration.Profile{{Name: "frontend"}})

	lineage := orchestration.NewLineage("lin-fe", "flow", "add ui component")
	plan := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, orchestration.Lens(""), "plan output")
	if err := lineage.AppendStep(plan); err != nil {
		t.Fatalf("append the plan: %v", err)
	}

	_, err := svc.SaveLineage(context.Background(), lineage)
	if err != nil {
		t.Fatalf("SaveLineage: %v", err)
	}

	content, ok := store.tasks["add-ui-component"]
	if !ok {
		t.Fatalf("task spec was not materialized: %v", store.tasks)
	}
	if !strings.Contains(content, "Test runner: npm run test") {
		t.Fatalf("task spec should carry resolved test runner, got:\n%s", content)
	}
}

func TestSaveLineageTaskSpecUsesDefaultTestRunnerWithoutVerifier(t *testing.T) {
	store := &fakeStore{}
	svc := NewService(store)

	lineage := orchestration.NewLineage("lin-go", "flow", "add api endpoint")
	plan := mkStep(t, lineage, "", 0, orchestration.StepKindOrchestrator, orchestration.Lens(""), "plan output")
	if err := lineage.AppendStep(plan); err != nil {
		t.Fatalf("append the plan: %v", err)
	}

	_, err := svc.SaveLineage(context.Background(), lineage)
	if err != nil {
		t.Fatalf("SaveLineage: %v", err)
	}

	content, ok := store.tasks["add-api-endpoint"]
	if !ok {
		t.Fatalf("task spec was not materialized: %v", store.tasks)
	}
	if !strings.Contains(content, "Test runner: go test ./... -count=1") {
		t.Fatalf("task spec should carry default test runner, got:\n%s", content)
	}
}
