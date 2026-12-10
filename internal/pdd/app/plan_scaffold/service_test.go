package plan_scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

func validInput() ScaffoldInput {
	return ScaffoldInput{
		Slug:             "test-feature",
		Title:            "Test Feature",
		Description:      "A test feature for scaffolding.",
		Size:             "M",
		DeliveryStrategy: "Single Pull Request a `develop`.",
		Dependencies:     []string{"internal/orchestration/pdd_plan_validator.go"},
		Specs: []SpecDef{
			{Title: "First spec", Description: "Does the first thing"},
			{Title: "Second spec", Description: "Does the second thing"},
		},
		InputContract:  "JSON input with slug and title.",
		OutputContract: "Generated files on disk.",
		SecurityResilience: SecurityResilience{
			Description:            "No destructive operations.",
			DestructiveTestingPlan: "sandbox validation in t.TempDir()",
		},
		Files: []string{"internal/pdd/app/plan_scaffold/service.go"},
		Tasks: []TaskDef{
			{Title: "Implement scaffolder"},
			{Title: "Add tests"},
		},
	}
}

func TestScaffoldGeneratesValidFiles(t *testing.T) {
	root := t.TempDir()
	svc := NewService(root)

	res, err := svc.Scaffold(validInput())
	if err != nil {
		t.Fatalf("Scaffold: %v", err)
	}
	if res.TaskPath == "" || res.PlanPath == "" {
		t.Fatalf("expected non-empty paths, got %+v", res)
	}
	if want := filepath.Join(root, "pdd", "plan", "test-feature.md"); res.PlanPath != want {
		t.Fatalf("PlanPath = %q, want %q", res.PlanPath, want)
	}

	planContent, err := os.ReadFile(res.PlanPath)
	if err != nil {
		t.Fatalf("read plan: %v", err)
	}
	if err := orchestration.ValidatePlanContentWithOptions(planContent, true); err != nil {
		t.Fatalf("generated plan must pass strict validation: %v\ncontent:\n%s", err, planContent)
	}
	if err := orchestration.ValidatePlanStrict(res.PlanPath); err != nil {
		t.Fatalf("ValidatePlanStrict on saved file: %v", err)
	}
	if !strings.Contains(string(planContent), "Tamaño estimado: M") {
		t.Fatalf("plan must contain Tamaño estimado")
	}
	if !strings.Contains(string(planContent), "Estrategia de entrega:") {
		t.Fatalf("plan must contain Estrategia de entrega")
	}
	for _, sec := range []string{
		"## 1. Descripción y alcance",
		"## 2. Dependencias previas",
		"## 3. Specs numeradas",
		"## 4. Contrato de entrada",
		"## 5. Contrato de salida",
		"## 6. Seguridad y resiliencia",
		"## 7. Archivos afectados",
	} {
		if !strings.Contains(string(planContent), sec) {
			t.Fatalf("missing canonical section %q", sec)
		}
	}
	if !strings.Contains(string(planContent), "Status: plan") {
		t.Fatalf("plan must identify its canonical column status")
	}

	taskContent, err := os.ReadFile(res.TaskPath)
	if err != nil {
		t.Fatalf("read task: %v", err)
	}
	for _, want := range []string{"# Task:", "## Specs", "## Tasks", "## Log", "test-feature"} {
		if !strings.Contains(string(taskContent), want) {
			t.Fatalf("task file missing %q:\n%s", want, taskContent)
		}
	}

	if _, err := os.Stat(filepath.Join(root, "pdd", "board.md")); !os.IsNotExist(err) {
		t.Fatalf("scaffold must not create pdd/board.md (ADR 0027), stat err = %v", err)
	}
}

func TestScaffoldFailsClosedOnExistingSlug(t *testing.T) {
	root := t.TempDir()
	svc := NewService(root)

	if _, err := svc.Scaffold(validInput()); err != nil {
		t.Fatalf("first Scaffold: %v", err)
	}
	// Second slug must not duplicate the first, and scaffolding the same
	// content again must fail closed because the files already exist.
	_, err := svc.Scaffold(validInput())
	if err == nil {
		t.Fatal("expected error when scaffolding an existing slug")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected already exists error, got %v", err)
	}

	if _, err := os.Stat(filepath.Join(root, "pdd", "board.md")); !os.IsNotExist(err) {
		t.Fatalf("scaffold must not create pdd/board.md, stat err = %v", err)
	}
}

func TestScaffoldRejectsInvalidInput(t *testing.T) {
	svc := NewService(t.TempDir())

	cases := []struct {
		name  string
		input ScaffoldInput
	}{
		{"missing slug", ScaffoldInput{Title: "T"}},
		{"invalid slug", ScaffoldInput{Slug: "Bad_Slug", Title: "T", Specs: []SpecDef{{Title: "S"}}}},
		{"missing title", ScaffoldInput{Slug: "ok", Specs: []SpecDef{{Title: "S"}}}},
		{"invalid size", ScaffoldInput{Slug: "ok", Title: "T", Size: "HUGE", Specs: []SpecDef{{Title: "S"}}}},
		{"missing specs", ScaffoldInput{Slug: "ok", Title: "T"}},
		{"spec missing title", ScaffoldInput{Slug: "ok", Title: "T", Specs: []SpecDef{{}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Scaffold(tc.input); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestScaffoldFailsValidationForHighRiskWithoutDestructivePlan(t *testing.T) {
	root := t.TempDir()
	svc := NewService(root)
	input := validInput()
	input.Slug = "high-risk"
	input.Files = []string{"internal/project/adapters/sqlite/store.go"}
	input.SecurityResilience = SecurityResilience{Description: "no plan"}

	_, err := svc.Scaffold(input)
	if err == nil {
		t.Fatal("expected strict validation to reject high-risk file without destructive testing plan")
	}
	if !strings.Contains(err.Error(), "validation") && !strings.Contains(strings.ToLower(err.Error()), "destructive") {
		t.Fatalf("expected validation/destructive error, got %v", err)
	}
	// No partial files may remain.
	if _, err := os.Stat(filepath.Join(root, "pdd", "tasks", "high-risk.md")); err == nil {
		t.Fatal("task file must not be left behind after failed validation")
	}
	if _, err := os.Stat(filepath.Join(root, "pdd", "active", "high-risk", "plan.md")); err == nil {
		t.Fatal("plan file must not be left behind after failed validation")
	}
}

func TestScaffoldFailsForLargeWithoutStackedDelivery(t *testing.T) {
	root := t.TempDir()
	svc := NewService(root)
	input := validInput()
	input.Slug = "large-thing"
	input.Size = "L"
	input.DeliveryStrategy = "Single Pull Request."

	_, err := svc.Scaffold(input)
	if err == nil {
		t.Fatal("expected validation to reject large plan without stacked delivery")
	}
	if _, err := os.Stat(filepath.Join(root, "pdd", "active", "large-thing", "plan.md")); err == nil {
		t.Fatal("no plan file may remain after failed validation")
	}
}

func TestGeneratePlanContentIncludesAllSections(t *testing.T) {
	content := GeneratePlanContent(validInput())
	if err := orchestration.ValidatePlanContentWithOptions([]byte(content), true); err != nil {
		t.Fatalf("want valid strict plan: %v\n%s", err, content)
	}
}
