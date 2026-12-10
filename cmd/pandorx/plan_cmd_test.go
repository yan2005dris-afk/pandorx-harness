package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testValidPlanMarkdown = `# Plan — Test CLI Plan

## 1. Descripción y alcance
Scope content.

Tamaño estimado: M (100-400 líneas).
Estrategia de entrega: Single Pull Request.

## 2. Dependencias previas
Prerequisites.

## 3. Specs numeradas
Numbered specs.

## 4. Contrato de entrada
Input contract.

## 5. Contrato de salida
Output contract.

## 6. Seguridad y resiliencia
Security notes.

## 7. Archivos afectados
Affected files.
`

const testInvalidPlanMarkdown = `# Plan — Incomplete Plan

## 1. Descripción y alcance
Scope content.

## 2. Dependencias previas
Prerequisites.
`

func TestPlanValidateCmd(t *testing.T) {
	tempDir := t.TempDir()

	validPlanPath := filepath.Join(tempDir, "valid_plan.md")
	if err := os.WriteFile(validPlanPath, []byte(testValidPlanMarkdown), 0644); err != nil {
		t.Fatal(err)
	}

	invalidPlanPath := filepath.Join(tempDir, "invalid_plan.md")
	if err := os.WriteFile(invalidPlanPath, []byte(testInvalidPlanMarkdown), 0644); err != nil {
		t.Fatal(err)
	}

	t.Run("valid plan passes", func(t *testing.T) {
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"plan", "validate", validPlanPath})

		err := root.Execute()
		if err != nil {
			t.Fatalf("expected plan validate to succeed, got error: %v", err)
		}
		if !strings.Contains(out.String(), "satisfies canonical PDD structure") {
			t.Fatalf("expected success message, got: %q", out.String())
		}
	})

	t.Run("invalid plan fails with error", func(t *testing.T) {
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"plan", "validate", invalidPlanPath})

		err := root.Execute()
		if err == nil {
			t.Fatal("expected plan validate to fail for invalid plan, got nil")
		}
		if !strings.Contains(err.Error(), "plan validation failed") {
			t.Fatalf("expected 'plan validation failed' in error, got: %v", err)
		}
	})

	t.Run("legacy plan without sizing fails strict, passes non-strict", func(t *testing.T) {
		legacyPath := filepath.Join(tempDir, "legacy_plan.md")
		legacy := "# Plan\n\n## 1. Descripción y alcance\nScope.\n\n## 2. Dependencias previas\nD.\n\n## 3. Specs numeradas\nS1.\n\n## 4. Contrato de entrada\nI.\n\n## 5. Contrato de salida\nO.\n\n## 6. Seguridad y resiliencia\nS.\n\n## 7. Archivos afectados\nF.\n"
		if err := os.WriteFile(legacyPath, []byte(legacy), 0644); err != nil {
			t.Fatal(err)
		}
		// Default (non-strict) tolerates legacy plans without sizing lines,
		// preserving backward compatibility with archived plans.
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"plan", "validate", legacyPath})
		if err := root.Execute(); err != nil {
			t.Fatalf("expected default validation to tolerate legacy plan: %v", err)
		}

		// Explicit strict mode requires the sizing lines.
		rootStrict := newRootCmd()
		var outStrict bytes.Buffer
		rootStrict.SetOut(&outStrict)
		rootStrict.SetErr(&outStrict)
		rootStrict.SetArgs([]string{"plan", "validate", "--strict=true", legacyPath})
		if err := rootStrict.Execute(); err == nil {
			t.Fatal("expected strict validation to fail without sizing lines")
		}

		root2 := newRootCmd()
		var out2 bytes.Buffer
		root2.SetOut(&out2)
		root2.SetErr(&out2)
		root2.SetArgs([]string{"plan", "validate", "--strict=false", legacyPath})
		if err := root2.Execute(); err != nil {
			t.Fatalf("expected non-strict to tolerate legacy plan: %v", err)
		}
	})

	t.Run("missing arguments fails", func(t *testing.T) {
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"plan", "validate"})

		err := root.Execute()
		if err == nil {
			t.Fatal("expected error when path is omitted, got nil")
		}
	})

	t.Run("non-existent file fails", func(t *testing.T) {
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"plan", "validate", filepath.Join(tempDir, "does_not_exist.md")})

		err := root.Execute()
		if err == nil {
			t.Fatal("expected error for non-existent file, got nil")
		}
	})
}

func TestPlanScaffoldHelpUsesCanonicalPlanPath(t *testing.T) {
	cmd := newPlanScaffoldCmd()
	if !strings.Contains(cmd.Long, "pdd/plan/<slug>.md") {
		t.Fatalf("scaffold help must name the canonical plan path, got: %q", cmd.Long)
	}
	if strings.Contains(cmd.Long, "pdd/active/<slug>/plan.md") {
		t.Fatalf("scaffold help must not advertise the legacy active path, got: %q", cmd.Long)
	}
}

func TestPlanScaffoldCmd(t *testing.T) {
	t.Run("scaffold from JSON file creates valid files", func(t *testing.T) {
		rootDir := t.TempDir()
		inputJSON := `{
  "slug": "cli-feature",
  "title": "CLI Feature",
  "description": "CLI scaffolding test.",
  "size": "M",
  "delivery_strategy": "Single Pull Request to develop.",
  "dependencies": ["internal/orchestration/pdd_plan_validator.go"],
  "specs": [{"title": "First spec", "description": "Does first thing"}],
  "input_contract": "JSON input.",
  "output_contract": "Files on disk.",
  "security_resilience": {"description": "sandbox validation"},
  "files": ["internal/pdd/app/plan_scaffold/service.go"],
  "tasks": [{"title": "Implement"}]
}`
		jsonPath := filepath.Join(rootDir, "input.json")
		if err := os.WriteFile(jsonPath, []byte(inputJSON), 0644); err != nil {
			t.Fatal(err)
		}

		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"plan", "scaffold", "--slug=cli-feature", "--root=" + rootDir, "--from-json=" + jsonPath})

		if err := root.Execute(); err != nil {
			t.Fatalf("plan scaffold: %v (output: %s)", err, out.String())
		}
		if !strings.Contains(out.String(), "Created") {
			t.Fatalf("expected paths in output, got: %s", out.String())
		}
		planPath := filepath.Join(rootDir, "pdd", "plan", "cli-feature.md")
		content, err := os.ReadFile(planPath)
		if err != nil {
			t.Fatalf("read plan: %v", err)
		}
		if !strings.Contains(string(content), "Tamaño estimado: M") {
			t.Fatalf("plan must contain Tamaño estimado:\n%s", content)
		}
		taskPath := filepath.Join(rootDir, "pdd", "tasks", "cli-feature.md")
		if _, err := os.Stat(taskPath); err != nil {
			t.Fatalf("task file missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(rootDir, "pdd", "board.md")); !os.IsNotExist(err) {
			t.Fatalf("plan scaffold must not create pdd/board.md, stat err = %v", err)
		}
	})

	t.Run("scaffold from stdin", func(t *testing.T) {
		rootDir := t.TempDir()
		inputJSON := `{"slug":"stdin-feature","title":"Stdin Feature","size":"M","delivery_strategy":"Single Pull Request.","specs":[{"title":"S1 title"}],"files":["x.go"]}`

		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetIn(strings.NewReader(inputJSON))
		root.SetArgs([]string{"plan", "scaffold", "--root=" + rootDir, "--from-json=-"})

		if err := root.Execute(); err != nil {
			t.Fatalf("plan scaffold from stdin: %v (output: %s)", err, out.String())
		}
		if _, err := os.Stat(filepath.Join(rootDir, "pdd", "plan", "stdin-feature.md")); err != nil {
			t.Fatalf("plan file missing after stdin scaffold: %v", err)
		}
	})

	t.Run("scaffold fails without slug and leaves no files", func(t *testing.T) {
		rootDir := t.TempDir()
		root := newRootCmd()
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs([]string{"plan", "scaffold", "--root=" + rootDir})

		if err := root.Execute(); err == nil {
			t.Fatal("expected error for missing slug")
		}
		if _, err := os.Stat(filepath.Join(rootDir, "pdd")); err == nil {
			entries, _ := os.ReadDir(filepath.Join(rootDir, "pdd"))
			if len(entries) != 0 {
				t.Fatalf("no files may remain after failed scaffold, found %v", entries)
			}
		}
	})
}
