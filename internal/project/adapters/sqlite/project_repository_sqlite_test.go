package sqlite_test

import (
	"context"
	"path/filepath"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newTestProjectRepo(t *testing.T) *projectsqlite.ProjectRepositorySQLite {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "project.db"), sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return projectsqlite.NewProjectRepositorySQLite(db)
}

func stageDecision(stage project.Stage, title string) *project.Decision {
	key, err := project.StageKey(stage)
	if err != nil {
		panic(err)
	}
	return &project.Decision{
		ID:       key,
		Category: project.CategoryDecision,
		Stage:    stage,
		Title:    title,
		Content:  title,
		Source:   project.ProvenanceUser,
	}
}

func TestPutAndGetDecision(t *testing.T) {
	repo := newTestProjectRepo(t)
	ctx := context.Background()

	decision := stageDecision(project.StageSystemNature, "Backend API")
	if err := repo.PutDecision(ctx, decision); err != nil {
		t.Fatalf("PutDecision: %v", err)
	}

	got, err := repo.GetDecision(ctx, "stage:01")
	if err != nil {
		t.Fatalf("GetDecision: %v", err)
	}
	if got == nil {
		t.Fatal("expected a decision")
	}
	if got.Title != "Backend API" {
		t.Fatalf("title = %q", got.Title)
	}
	if got.Stage != project.StageSystemNature {
		t.Fatalf("stage = %q", got.Stage)
	}
}

func TestPutAndGetInspection(t *testing.T) {
	repo := newTestProjectRepo(t)
	ctx := context.Background()
	if got, err := repo.GetInspection(ctx); err != nil || got != nil {
		t.Fatalf("GetInspection before write = (%#v, %v), want (nil, nil)", got, err)
	}
	inspection := &project.Inspection{
		Root:         "/workspace/project",
		Greenfield:   false,
		Signals:      []project.Signal{{Name: "entrypoint.cli", Evidence: "cmd/main.go: package main"}},
		Dependencies: []string{"github.com/charmbracelet/bubbletea"},
	}
	if err := repo.PutInspection(ctx, inspection); err != nil {
		t.Fatalf("PutInspection: %v", err)
	}
	got, err := repo.GetInspection(ctx)
	if err != nil {
		t.Fatalf("GetInspection: %v", err)
	}
	if got == nil || got.Root != inspection.Root || got.Greenfield != inspection.Greenfield {
		t.Fatalf("inspection = %#v, want root %q and non-greenfield", got, inspection.Root)
	}
	if got.Schema != project.SchemaInspection || len(got.Signals) != 1 || got.Signals[0] != inspection.Signals[0] {
		t.Fatalf("stored inspection details = %#v", got)
	}
	if len(got.Dependencies) != 1 || got.Dependencies[0] != inspection.Dependencies[0] {
		t.Fatalf("stored dependencies = %#v", got.Dependencies)
	}
}

func TestSupersedeDecisionsIsAtomic(t *testing.T) {
	repo := newTestProjectRepo(t)
	ctx := context.Background()
	old := &project.Decision{ID: "legacy", Category: project.CategoryConvention, Title: "Old rule", Content: "old", Source: project.ProvenanceUser, State: project.MemoryStateApproved}
	if err := repo.PutDecision(ctx, old); err != nil {
		t.Fatalf("seed old decision: %v", err)
	}
	old.State, old.SupersededBy = project.MemoryStateSuperseded, "legacy-v2"
	replacement := &project.Decision{ID: "legacy-v2", Version: 2, Category: project.CategoryConvention, Title: "New rule", Content: "new", Source: project.ProvenanceDerived, Evidence: []string{"docs/rules.md"}, Provenance: project.MemoryProvenanceRepositoryEvidence, State: project.MemoryStateProposed}
	if _, err := repo.DB().ExecContext(ctx, `CREATE TRIGGER fail_previous_supersede BEFORE UPDATE ON project_decisions WHEN OLD.id='legacy' BEGIN SELECT RAISE(ABORT, 'simulated supersede failure'); END;`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
	if err := repo.SupersedeDecisions(ctx, old, replacement); err == nil {
		t.Fatal("SupersedeDecisions error = nil, want trigger failure")
	}
	gotOld, err := repo.GetDecision(ctx, "legacy")
	if err != nil {
		t.Fatalf("GetDecision old after rollback: %v", err)
	}
	gotReplacement, err := repo.GetDecision(ctx, "legacy-v2")
	if err != nil {
		t.Fatalf("GetDecision replacement after rollback: %v", err)
	}
	if gotOld == nil || gotOld.State != project.MemoryStateApproved || gotOld.SupersededBy != "" {
		t.Fatalf("old row changed despite rollback: %#v", gotOld)
	}
	if gotReplacement != nil {
		t.Fatalf("replacement row survived rollback: %#v", gotReplacement)
	}
	if _, err := repo.DB().ExecContext(ctx, `DROP TRIGGER fail_previous_supersede;`); err != nil {
		t.Fatalf("drop failure trigger: %v", err)
	}
	if err := repo.SupersedeDecisions(ctx, old, replacement); err != nil {
		t.Fatalf("SupersedeDecisions after removing trigger: %v", err)
	}
	gotOld, err = repo.GetDecision(ctx, "legacy")
	if err != nil {
		t.Fatalf("GetDecision old after successful supersede: %v", err)
	}
	gotReplacement, err = repo.GetDecision(ctx, "legacy-v2")
	if err != nil {
		t.Fatalf("GetDecision replacement after successful supersede: %v", err)
	}
	if gotOld.State != project.MemoryStateSuperseded || gotOld.SupersededBy != "legacy-v2" || gotReplacement == nil || gotReplacement.Version != 2 {
		t.Fatalf("successful supersede link = old:%#v replacement:%#v", gotOld, gotReplacement)
	}
}

func TestGetDecisionMissingReturnsNil(t *testing.T) {
	repo := newTestProjectRepo(t)
	got, err := repo.GetDecision(context.Background(), "stage:01")
	if err != nil {
		t.Fatalf("GetDecision: %v", err)
	}
	if got != nil {
		t.Fatalf("expected nil, got %v", got)
	}
}

func TestPutDecisionOverwrites(t *testing.T) {
	repo := newTestProjectRepo(t)
	ctx := context.Background()

	if err := repo.PutDecision(ctx, stageDecision(project.StageScopeMVP, "First")); err != nil {
		t.Fatalf("PutDecision: %v", err)
	}
	if err := repo.PutDecision(ctx, stageDecision(project.StageScopeMVP, "Second")); err != nil {
		t.Fatalf("PutDecision: %v", err)
	}
	got, err := repo.GetDecision(ctx, "stage:02")
	if err != nil {
		t.Fatalf("GetDecision: %v", err)
	}
	if got == nil || got.Title != "Second" {
		t.Fatalf("got %v", got)
	}
}

func TestListStagesReturnsStagesInWizardOrder(t *testing.T) {
	repo := newTestProjectRepo(t)
	ctx := context.Background()

	for _, stage := range []project.Stage{
		project.StageObservability,
		project.StageSystemNature,
		project.StageAuthSecurity,
	} {
		if err := repo.PutDecision(ctx, stageDecision(stage, string(stage))); err != nil {
			t.Fatalf("PutDecision(%q): %v", stage, err)
		}
	}

	stages, err := repo.ListStages(ctx)
	if err != nil {
		t.Fatalf("ListStages: %v", err)
	}
	want := []project.Stage{project.StageSystemNature, project.StageAuthSecurity, project.StageObservability}
	if len(stages) != len(want) {
		t.Fatalf("got %d stages, want %d", len(stages), len(want))
	}
	for i, stage := range want {
		if stages[i].Stage != stage {
			t.Fatalf("stages[%d] = %q, want %q", i, stages[i].Stage, stage)
		}
	}
}

func TestGetStage(t *testing.T) {
	repo := newTestProjectRepo(t)
	ctx := context.Background()

	if err := repo.PutDecision(ctx, stageDecision(project.StageDataArchitecture, "Relational")); err != nil {
		t.Fatalf("PutDecision: %v", err)
	}
	got, err := repo.GetStage(ctx, project.StageDataArchitecture)
	if err != nil {
		t.Fatalf("GetStage: %v", err)
	}
	if got == nil || got.Title != "Relational" {
		t.Fatalf("got %v", got)
	}

	missing, err := repo.GetStage(ctx, project.StageObservability)
	if err != nil {
		t.Fatalf("GetStage: %v", err)
	}
	if missing != nil {
		t.Fatalf("expected nil, got %v", missing)
	}
}
