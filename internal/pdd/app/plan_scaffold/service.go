// Package plan_scaffold provides the deterministic PDD scaffolder that
// generates canonical pdd/tasks/<slug>.md and pdd/plan/<slug>.md
// files from a structured input, validates them with the strict plan
// validator. It does not write any derived index (ADR 0027).
package plan_scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// SpecDef describes a single numbered specification (S1..Sn).
type SpecDef struct {
	ID          string `json:"id,omitempty"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// TaskDef describes a single work-unit task (T1..Tn).
type TaskDef struct {
	ID          string `json:"id,omitempty"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// SecurityResilience carries Section 6 data.
type SecurityResilience struct {
	Description            string `json:"description,omitempty"`
	DestructiveTestingPlan string `json:"destructive_testing_plan,omitempty"`
	// DestructiveTestingPlanAlt accepts the camelCase variant some clients send.
	DestructiveTestingPlanAlt string `json:"destructiveTestingPlan,omitempty"`
}

// ScaffoldInput is the structured compact input for scaffolding a work item.
type ScaffoldInput struct {
	Slug               string             `json:"slug"`
	Title              string             `json:"title"`
	Description        string             `json:"description,omitempty"`
	Size               string             `json:"size,omitempty"`
	DeliveryStrategy   string             `json:"delivery_strategy,omitempty"`
	Dependencies       []string           `json:"dependencies,omitempty"`
	Specs              []SpecDef          `json:"specs,omitempty"`
	InputContract      string             `json:"input_contract,omitempty"`
	OutputContract     string             `json:"output_contract,omitempty"`
	SecurityResilience SecurityResilience `json:"security_resilience,omitempty"`
	Files              []string           `json:"files,omitempty"`
	Tasks              []TaskDef          `json:"tasks,omitempty"`
}

// ScaffoldResult lists the paths that were created.
type ScaffoldResult struct {
	TaskPath string `json:"task_path"`
	PlanPath string `json:"plan_path"`
}

// ScaffoldService scaffolds PDD work items under a repository root.
type ScaffoldService struct {
	RootDir string
}

// NewService creates a ScaffoldService rooted at rootDir.
func NewService(rootDir string) *ScaffoldService {
	if strings.TrimSpace(rootDir) == "" {
		rootDir = "."
	}
	return &ScaffoldService{RootDir: rootDir}
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ValidateInput checks the scaffold input for missing or malformed fields.
func ValidateInput(input ScaffoldInput) error {
	slug := strings.TrimSpace(input.Slug)
	if slug == "" {
		return fmt.Errorf("plan_scaffold: slug is required")
	}
	if !slugRe.MatchString(slug) {
		return fmt.Errorf("plan_scaffold: invalid slug %q: must match ^[a-z0-9][a-z0-9-]*$", slug)
	}
	if strings.TrimSpace(input.Title) == "" {
		return fmt.Errorf("plan_scaffold: title is required")
	}
	switch size := strings.ToUpper(strings.TrimSpace(input.Size)); size {
	case "", "S", "M", "L", "XL":
		// ok
	default:
		return fmt.Errorf("plan_scaffold: invalid size %q: must be S, M, L, or XL", input.Size)
	}
	if len(input.Specs) == 0 {
		return fmt.Errorf("plan_scaffold: at least one spec is required")
	}
	for i, s := range input.Specs {
		if strings.TrimSpace(s.Title) == "" {
			return fmt.Errorf("plan_scaffold: spec %d is missing title", i+1)
		}
	}
	return nil
}

func normalizeSize(size string) string {
	size = strings.ToUpper(strings.TrimSpace(size))
	if size == "" {
		return "M"
	}
	return size
}

func estimatedLinesForSize(size string) string {
	switch strings.ToUpper(size) {
	case "S":
		return "~10-50 líneas"
	case "M":
		return "~100-400 líneas"
	case "L":
		return "~500-800 líneas"
	case "XL":
		return "~900-1500 líneas"
	default:
		return "~100-400 líneas"
	}
}

func destructivePlanOf(sr SecurityResilience) string {
	if strings.TrimSpace(sr.DestructiveTestingPlan) != "" {
		return sr.DestructiveTestingPlan
	}
	return sr.DestructiveTestingPlanAlt
}

// GeneratePlanContent renders the canonical 7-section plan.md content.
func GeneratePlanContent(input ScaffoldInput) string {
	title := strings.TrimSpace(input.Title)
	desc := strings.TrimSpace(input.Description)
	if desc == "" {
		desc = title
	}
	size := normalizeSize(input.Size)
	delivery := strings.TrimSpace(input.DeliveryStrategy)
	if delivery == "" {
		delivery = "Single Pull Request a `develop`."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Plan: %s\n\n", title)
	b.WriteString("Status: plan\n\n")
	b.WriteString("## 1. Descripción y alcance\n")
	fmt.Fprintf(&b, "%s\n\n", desc)
	fmt.Fprintf(&b, "Tamaño estimado: %s (%s).\n", size, estimatedLinesForSize(size))
	fmt.Fprintf(&b, "Estrategia de entrega: %s\n\n", delivery)

	b.WriteString("## 2. Dependencias previas\n")
	if len(input.Dependencies) == 0 {
		b.WriteString("- Ninguna\n\n")
	} else {
		for _, d := range input.Dependencies {
			fmt.Fprintf(&b, "- %s\n", strings.TrimSpace(d))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 3. Specs numeradas\n")
	for i, s := range input.Specs {
		id := strings.TrimSpace(s.ID)
		if id == "" {
			id = fmt.Sprintf("S%d", i+1)
		}
		t := strings.TrimSpace(s.Title)
		d := strings.TrimSpace(s.Description)
		if d != "" {
			fmt.Fprintf(&b, "- **%s**: %s — %s\n", id, t, d)
		} else {
			fmt.Fprintf(&b, "- **%s**: %s\n", id, t)
		}
	}
	b.WriteString("\n")

	b.WriteString("## 4. Contrato de entrada\n")
	if ic := strings.TrimSpace(input.InputContract); ic != "" {
		fmt.Fprintf(&b, "%s\n\n", ic)
	} else {
		b.WriteString("A definir por el orquestador.\n\n")
	}

	b.WriteString("## 5. Contrato de salida\n")
	if oc := strings.TrimSpace(input.OutputContract); oc != "" {
		fmt.Fprintf(&b, "%s\n\n", oc)
	} else {
		b.WriteString("A definir por el orquestador.\n\n")
	}

	b.WriteString("## 6. Seguridad y resiliencia\n")
	hasSecurity := false
	if d := strings.TrimSpace(input.SecurityResilience.Description); d != "" {
		fmt.Fprintf(&b, "%s\n", d)
		hasSecurity = true
	}
	if dtp := strings.TrimSpace(destructivePlanOf(input.SecurityResilience)); dtp != "" {
		fmt.Fprintf(&b, "- Destructive Testing Plan:\n  %s\n", dtp)
		hasSecurity = true
	}
	if !hasSecurity {
		b.WriteString("- Sin riesgos adicionales identificados. Validación existente cubre regresiones.\n")
	}
	b.WriteString("\n")

	b.WriteString("## 7. Archivos afectados\n")
	if len(input.Files) == 0 {
		b.WriteString("- Ninguno\n")
	} else {
		for _, f := range input.Files {
			fmt.Fprintf(&b, "- `%s`\n", strings.TrimSpace(f))
		}
	}
	return b.String()
}

// GenerateTaskContent renders pdd/tasks/<slug>.md content.
func GenerateTaskContent(input ScaffoldInput) string {
	title := strings.TrimSpace(input.Title)
	slug := strings.TrimSpace(input.Slug)
	today := time.Now().UTC().Format("2006-01-02")
	var b strings.Builder
	fmt.Fprintf(&b, "# Task: %s\n\n", title)
	fmt.Fprintf(&b, "Slug: %s\n", slug)
	b.WriteString("Status: active\n")
	fmt.Fprintf(&b, "Date: %s\n\n", today)

	b.WriteString("## Context\n\n")
	if d := strings.TrimSpace(input.Description); d != "" {
		fmt.Fprintf(&b, "%s\n\n", d)
	} else {
		fmt.Fprintf(&b, "%s\n\n", title)
	}

	b.WriteString("## Specs\n\n")
	for i, s := range input.Specs {
		id := strings.TrimSpace(s.ID)
		if id == "" {
			id = fmt.Sprintf("S%d", i+1)
		}
		t := strings.TrimSpace(s.Title)
		d := strings.TrimSpace(s.Description)
		if d != "" {
			fmt.Fprintf(&b, "%s. %s: %s\n", id, t, d)
		} else {
			fmt.Fprintf(&b, "%s. %s\n", id, t)
		}
	}
	b.WriteString("\n")

	b.WriteString("## Tasks\n\n")
	if len(input.Tasks) == 0 {
		b.WriteString("- [ ] T1: Implementación del work item\n\n")
	} else {
		for i, t := range input.Tasks {
			id := strings.TrimSpace(t.ID)
			if id == "" {
				id = fmt.Sprintf("T%d", i+1)
			}
			line := strings.TrimSpace(t.Title)
			if d := strings.TrimSpace(t.Description); d != "" {
				line = line + ": " + d
			}
			fmt.Fprintf(&b, "- [ ] %s: %s\n", id, line)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Log\n\n")
	fmt.Fprintf(&b, "- L1: Task scaffolded for slug %q: %s.\n", slug, title)
	return b.String()
}

// Scaffold validates, generates and persists both files atomically and
// updates the board. If the generated plan fails strict validation, no
// file is left behind.
func (s *ScaffoldService) Scaffold(input ScaffoldInput) (ScaffoldResult, error) {
	if err := ValidateInput(input); err != nil {
		return ScaffoldResult{}, err
	}

	slug := strings.TrimSpace(input.Slug)
	root := s.RootDir
	if root == "" {
		root = "."
	}

	taskPath := filepath.Join(root, "pdd", "tasks", slug+".md")
	planPath := filepath.Join(root, "pdd", "plan", slug+".md")

	// Fail closed if either destination already exists.
	if _, err := os.Stat(taskPath); err == nil {
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: task file already exists: %s", taskPath)
	} else if !os.IsNotExist(err) {
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: stat task file: %w", err)
	}
	if _, err := os.Stat(planPath); err == nil {
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: plan file already exists: %s", planPath)
	} else if !os.IsNotExist(err) {
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: stat plan file: %w", err)
	}

	planContent := GeneratePlanContent(input)
	taskContent := GenerateTaskContent(input)

	if err := orchestration.ValidatePlanContentWithOptions([]byte(planContent), true); err != nil {
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: generated plan fails validation: %w", err)
	}

	// Write both files atomically; roll back on partial failure.
	if err := os.MkdirAll(filepath.Dir(taskPath), 0o755); err != nil {
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: mkdir tasks: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(planPath), 0o755); err != nil {
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: mkdir plan: %w", err)
	}

	if err := writeFileAtomic(taskPath, []byte(taskContent)); err != nil {
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: write task file: %w", err)
	}
	if err := writeFileAtomic(planPath, []byte(planContent)); err != nil {
		_ = os.Remove(taskPath)
		return ScaffoldResult{}, fmt.Errorf("plan_scaffold: write plan file: %w", err)
	}

	return ScaffoldResult{
		TaskPath: taskPath,
		PlanPath: planPath,
	}, nil
}

// writeFileAtomic writes content to path via a temporary file and rename,
// so a partial write never leaves a truncated file behind.
func writeFileAtomic(path string, content []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".scaffold-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}
