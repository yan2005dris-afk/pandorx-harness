package domain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleValidPlan = `# Plan — Test Plan

## 1. Descripción y alcance
Some scope.

## 2. Dependencias previas
Some dependencies.

## 3. Specs numeradas
S1, S2.

## 4. Contrato de entrada
Inputs.

## 5. Contrato de salida
Outputs.

## 6. Seguridad y resiliencia
Security.

## 7. Archivos afectados
Files.
`

func TestValidatePlanSections_TableDriven(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantErr     bool
		errContains string
	}{
		{
			name:    "valid canonical plan",
			content: sampleValidPlan,
			wantErr: false,
		},
		{
			name: "valid with extra trailing title annotation in section 7",
			content: `# Plan
## 1. Descripción y alcance
...
## 2. Dependencias previas
...
## 3. Specs numeradas
...
## 4. Contrato de entrada
...
## 5. Contrato de salida
...
## 6. Seguridad y resiliencia
...
## 7. Archivos afectados (Rutas reales)
...
`,
			wantErr: false,
		},
		{
			name:        "empty content",
			content:     "   \n\t  ",
			wantErr:     true,
			errContains: "plan content is empty",
		},
		{
			name: "missing section 4",
			content: `# Plan
## 1. Descripción y alcance
...
## 2. Dependencias previas
...
## 3. Specs numeradas
...
## 5. Contrato de salida
...
## 6. Seguridad y resiliencia
...
## 7. Archivos afectados
...
`,
			wantErr:     true,
			errContains: "canonical sections are out of order: expected section 4 (Contrato de entrada)",
		},
		{
			name: "missing section 7 at the end",
			content: `# Plan
## 1. Descripción y alcance
...
## 2. Dependencias previas
...
## 3. Specs numeradas
...
## 4. Contrato de entrada
...
## 5. Contrato de salida
...
## 6. Seguridad y resiliencia
...
`,
			wantErr:     true,
			errContains: "missing canonical section 7",
		},
		{
			name: "out of order sections (3 before 2)",
			content: `# Plan
## 1. Descripción y alcance
...
## 3. Specs numeradas
...
## 2. Dependencias previas
...
## 4. Contrato de entrada
...
## 5. Contrato de salida
...
## 6. Seguridad y resiliencia
...
## 7. Archivos afectados
...
`,
			wantErr:     true,
			errContains: "canonical sections are out of order: expected section 2 (Dependencias previas), but encountered section 3 (Specs numeradas)",
		},
		{
			name: "section is H3 instead of H2",
			content: `# Plan
## 1. Descripción y alcance
...
### 2. Dependencias previas
...
## 3. Specs numeradas
...
## 4. Contrato de entrada
...
## 5. Contrato de salida
...
## 6. Seguridad y resiliencia
...
## 7. Archivos afectados
...
`,
			wantErr:     true,
			errContains: "canonical section 2 (Dependencias previas) must be an H2 heading ('##'), but found H3",
		},
		{
			name: "section is H1 instead of H2",
			content: `# Plan
# 1. Descripción y alcance
...
## 2. Dependencias previas
...
## 3. Specs numeradas
...
## 4. Contrato de entrada
...
## 5. Contrato de salida
...
## 6. Seguridad y resiliencia
...
## 7. Archivos afectados
...
`,
			wantErr:     true,
			errContains: "canonical section 1 (Descripción y alcance) must be an H2 heading ('##'), but found H1",
		},
		{
			name: "duplicate section",
			content: `# Plan
## 1. Descripción y alcance
...
## 1. Descripción y alcance
...
## 2. Dependencias previas
...
## 3. Specs numeradas
...
## 4. Contrato de entrada
...
## 5. Contrato de salida
...
## 6. Seguridad y resiliencia
...
## 7. Archivos afectados
...
`,
			wantErr:     true,
			errContains: "duplicate or repeated canonical section 1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sections, err := ValidatePlanSections(tc.content)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (sections: %v)", sections)
				}
				if tc.errContains != "" && !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("expected error to contain %q, got %q", tc.errContains, err.Error())
				}
			} else {
				if err != nil {
					t.Fatalf("expected no error, got: %v", err)
				}
				if len(sections) != 7 {
					t.Fatalf("expected 7 matched sections, got %d", len(sections))
				}
			}
		})
	}
}

const sampleSizedPlan = `# Plan — Sized Plan

## 1. Descripción y alcance
Scope.

Tamaño estimado: Estándar (M, ~100-180 líneas).
Estrategia de entrega: Single Pull Request a develop.

## 2. Dependencias previas
Deps.

## 3. Specs numeradas
S1, S2.

## 4. Contrato de entrada
Inputs.

## 5. Contrato de salida
Outputs.

## 6. Seguridad y resiliencia
Security.

## 7. Archivos afectados
Files.
`

func sizedPlan(sizeLine, deliveryLine string) string {
	return "# Plan\n\n## 1. Descripción y alcance\nScope.\n\n" +
		sizeLine + "\n" + deliveryLine + "\n\n" +
		"## 2. Dependencias previas\nDeps.\n\n## 3. Specs numeradas\nS1.\n\n" +
		"## 4. Contrato de entrada\nInputs.\n\n## 5. Contrato de salida\nOutputs.\n\n" +
		"## 6. Seguridad y resiliencia\nSecurity.\n\n## 7. Archivos afectados\nFiles.\n"
}

func TestParseTaskSizing_TableDriven(t *testing.T) {
	tests := []struct {
		name      string
		content   string
		wantSize  string
		wantLines int
		wantDeliv string
		wantStack bool
	}{
		{"standard M", sampleSizedPlan, "M", 100, "Single Pull Request a develop.", false},
		{"trivial S inline", sizedPlan("Tamaño estimado: S (<100 líneas)", "Estrategia de entrega: commit"), "S", 100, "commit", false},
		{"large L stacked", sizedPlan("Tamaño estimado: Large (L, >400 lines)", "Estrategia de entrega: Stacked PRs"), "L", 400, "Stacked PRs", true},
		{"extra large XL work units", sizedPlan("Estimated size: XL (>600 lines)", "Delivery strategy: Work Units with Stacked PRs"), "XL", 600, "Work Units with Stacked PRs", true},
		{"missing sizing tolerated", sampleValidPlan, "", 0, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseTaskSizing(tc.content)
			if got.Size != tc.wantSize {
				t.Fatalf("size: want %q got %q", tc.wantSize, got.Size)
			}
			if got.EstimatedLines != tc.wantLines {
				t.Fatalf("estimated lines: want %d got %d (size=%q)", tc.wantLines, got.EstimatedLines, got.Size)
			}
			if got.DeliveryStrategy != tc.wantDeliv {
				t.Fatalf("delivery: want %q got %q", tc.wantDeliv, got.DeliveryStrategy)
			}
			if got.RequiresStacked != tc.wantStack {
				t.Fatalf("requiresStacked: want %v got %v", tc.wantStack, got.RequiresStacked)
			}
		})
	}
}

func TestValidateTaskSizing_TableDriven(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		wantErr     bool
		errContains string
	}{
		{"valid standard", sampleSizedPlan, false, ""},
		{"trivial commit ok", sizedPlan("Tamaño estimado: S", "Estrategia de entrega: commit"), false, ""},
		{"large without stacked fails", sizedPlan("Tamaño estimado: L (>500 lines)", "Estrategia de entrega: Single Pull Request"), true, "Stacked PRs"},
		{"xl without delivery fails", sizedPlan("Tamaño estimado: XL", ""), true, "Stacked PRs"},
		{"large with stacked passes", sizedPlan("Tamaño estimado: L", "Estrategia de entrega: Stacked PRs (gh-stack)"), false, ""},
		{"large with work units passes", sizedPlan("Tamaño estimado: XL", "Estrategia de entrega: decomposition into Work Units"), false, ""},
		{"missing sizing legacy passes", sampleValidPlan, false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateTaskSizing(tc.content)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.errContains != "" && !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("expected error to contain %q, got %q", tc.errContains, err.Error())
				}
				// Non-strict content validation must also reject declared L/XL.
				if cerr := ValidatePlanContent([]byte(tc.content)); cerr == nil {
					t.Fatal("expected ValidatePlanContent to also fail for declared large without stacked")
				}
			} else {
				if err != nil {
					t.Fatalf("expected no sizing error, got: %v", err)
				}
				if cerr := ValidatePlanContent([]byte(tc.content)); cerr != nil {
					t.Fatalf("expected ValidatePlanContent to pass, got: %v", cerr)
				}
			}
		})
	}
}

func TestValidatePlanContentStrict_TableDriven(t *testing.T) {
	valid := sizedPlan("Tamaño estimado: M (100-400)", "Estrategia de entrega: Single Pull Request")
	if err := ValidatePlanContentStrict([]byte(valid)); err != nil {
		t.Fatalf("strict valid M should pass: %v", err)
	}
	largeStacked := sizedPlan("Tamaño estimado: L", "Estrategia de entrega: Stacked PRs")
	if err := ValidatePlanContentStrict([]byte(largeStacked)); err != nil {
		t.Fatalf("strict valid L stacked should pass: %v", err)
	}
	if err := ValidatePlanContentStrict([]byte(sampleValidPlan)); err == nil {
		t.Fatal("strict should require sizing lines on legacy plan")
	} else if !strings.Contains(err.Error(), "Tamaño estimado") {
		t.Fatalf("strict missing-sizing error should mention Tamaño estimado, got %q", err.Error())
	}
	noDelivery := sizedPlan("Tamaño estimado: M", "")
	if err := ValidatePlanContentStrict([]byte(noDelivery)); err == nil {
		t.Fatal("strict should require delivery line")
	} else if !strings.Contains(err.Error(), "Estrategia de entrega") {
		t.Fatalf("strict missing-delivery error should mention Estrategia de entrega, got %q", err.Error())
	}
	// Non-strict tolerates the same legacy content.
	if err := ValidatePlanContent([]byte(noDelivery)); err != nil {
		t.Fatalf("non-strict should tolerate missing delivery for M, got: %v", err)
	}
	if err := ValidatePlanContent([]byte(sampleValidPlan)); err != nil {
		t.Fatalf("non-strict should tolerate missing sizing, got: %v", err)
	}
}

func TestValidatePlan_FileAndLimit(t *testing.T) {
	tempDir := t.TempDir()

	t.Run("valid file", func(t *testing.T) {
		filePath := filepath.Join(tempDir, "valid_plan.md")
		if err := os.WriteFile(filePath, []byte(sampleValidPlan), 0644); err != nil {
			t.Fatal(err)
		}
		if err := ValidatePlan(filePath); err != nil {
			t.Fatalf("expected valid plan to pass, got: %v", err)
		}
	})

	t.Run("non-existent file", func(t *testing.T) {
		filePath := filepath.Join(tempDir, "non_existent.md")
		if err := ValidatePlan(filePath); err == nil {
			t.Fatal("expected error for non-existent file, got nil")
		}
	})

	t.Run("file exceeding 2MB limit", func(t *testing.T) {
		filePath := filepath.Join(tempDir, "huge_plan.md")
		hugeContent := make([]byte, MaxPlanFileSize+10)
		for i := range hugeContent {
			hugeContent[i] = 'a'
		}
		if err := os.WriteFile(filePath, hugeContent, 0644); err != nil {
			t.Fatal(err)
		}
		err := ValidatePlan(filePath)
		if err == nil {
			t.Fatal("expected error for file exceeding 2MB, got nil")
		}
		if !strings.Contains(err.Error(), "exceeds maximum size limit") {
			t.Fatalf("unexpected error message: %v", err)
		}
	})
}

func destructivePlan(section6Body, section7Body string) string {
	return "# Plan\n\n## 1. Descripción y alcance\nScope.\n\n" +
		"Tamaño estimado: M (100-400)\nEstrategia de entrega: Single Pull Request\n\n" +
		"## 2. Dependencias previas\nDeps.\n\n## 3. Specs numeradas\nS1.\n\n" +
		"## 4. Contrato de entrada\nInputs.\n\n## 5. Contrato de salida\nOutputs.\n\n" +
		"## 6. Seguridad y resiliencia\n" + section6Body + "\n\n## 7. Archivos afectados\n" + section7Body + "\n"
}

func TestIsHighRiskPlan_TableDriven(t *testing.T) {
	tests := []struct {
		name     string
		section7 string
		wantHigh bool
	}{
		{"sqlite", "- `internal/x/adapters/sqlite/store.go`", true},
		{"bbolt", "- `internal/y/adapters/bbolt/sink.go`", true},
		{"migration", "- `migrations/00001_create.sql`", true},
		{"schema", "- `docs/schema.md`", true},
		{"state.go", "- `internal/shared/domain/state.go`", true},
		{"non high-risk docs", "- `docs/pdd/README.md`", false},
		{"non high-risk app code", "- `cmd/pandorx/main.go`", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			content := destructivePlan("Security.", tc.section7)
			if got := IsHighRiskPlan(content); got != tc.wantHigh {
				t.Fatalf("IsHighRiskPlan: want %v got %v", tc.wantHigh, got)
			}
		})
	}
}

func TestHasDestructiveTestingStrategy_TableDriven(t *testing.T) {
	tests := []struct {
		name     string
		section6 string
		wantHas  bool
	}{
		{"sandbox", "Ephemeral sandbox DB validation.", true},
		{"ephemeral", "Use ephemeral databases in tests.", true},
		{"destructive", "Destructive testing plan.", true},
		{"rollback", "Rollback checks for migrations.", true},
		{"stress", "Stress test under load.", true},
		{"concurrency", "Concurrency lock contention tests.", true},
		{"read-only", "Read-only disk handling.", true},
		{"no strategy", "Security review only.", false},
		{"empty", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			content := destructivePlan(tc.section6, "Files.")
			if got := HasDestructiveTestingStrategy(content); got != tc.wantHas {
				t.Fatalf("HasDestructiveTestingStrategy: want %v got %v", tc.wantHas, got)
			}
		})
	}
}

func TestValidateDestructiveTestingPlan_TableDriven(t *testing.T) {
	tests := []struct {
		name     string
		section6 string
		section7 string
		wantErr  bool
	}{
		{"high-risk without strategy fails", "Security review only.", "- `internal/x/adapters/sqlite/store.go`", true},
		{"high-risk with sandbox passes", "Ephemeral sandbox DB validation.", "- `internal/x/adapters/sqlite/store.go`", false},
		{"high-risk with rollback passes", "Rollback test for bbolt migrations.", "- `internal/y/adapters/bbolt/sink.go`", false},
		{"non high-risk without strategy passes", "Security review only.", "- `docs/pdd/README.md`", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			content := destructivePlan(tc.section6, tc.section7)
			err := ValidateDestructiveTestingPlan(content)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if !strings.Contains(err.Error(), "Destructive Testing Plan") {
					t.Fatalf("error should mention Destructive Testing Plan, got %q", err.Error())
				}
				if !strings.Contains(err.Error(), "Section 6") {
					t.Fatalf("error should mention Section 6, got %q", err.Error())
				}
			} else if err != nil {
				t.Fatalf("expected no error, got: %v", err)
			}
		})
	}
}

func TestValidatePlanContentStrict_HighRiskDestructiveTesting(t *testing.T) {
	highRiskNoStrategy := destructivePlan("Security review only.", "- `internal/shared/domain/state.go`")
	if err := ValidatePlanContentStrict([]byte(highRiskNoStrategy)); err == nil {
		t.Fatal("strict should reject high-risk plan without destructive testing strategy")
	} else if !strings.Contains(err.Error(), "Destructive Testing Plan") {
		t.Fatalf("strict error should mention Destructive Testing Plan, got %q", err.Error())
	}
	// Non-strict tolerates the same high-risk plan (archived tolerance).
	if err := ValidatePlanContent([]byte(highRiskNoStrategy)); err != nil {
		t.Fatalf("non-strict should tolerate high-risk plan without strategy, got: %v", err)
	}

	highRiskWithStrategy := destructivePlan("Destructive Testing Plan: ephemeral sandbox DB, rollback checks, read-only disk, lock contention stress.", "- `internal/x/adapters/sqlite/store.go`")
	if err := ValidatePlanContentStrict([]byte(highRiskWithStrategy)); err != nil {
		t.Fatalf("strict should accept high-risk plan with destructive testing strategy, got: %v", err)
	}

	nonHighRiskNoStrategy := destructivePlan("Security review only.", "- `docs/pdd/README.md`")
	if err := ValidatePlanContentStrict([]byte(nonHighRiskNoStrategy)); err != nil {
		t.Fatalf("strict should accept non-high-risk plan without destructive strategy, got: %v", err)
	}

	// Each keyword alone satisfies strict mode.
	for _, kw := range []string{"sandbox", "ephemeral", "destructive", "rollback", "stress", "concurrency", "read-only"} {
		plan := destructivePlan("Strategy: "+kw+" validation.", "- `migrations/00001_create.sql`")
		if err := ValidatePlanContentStrict([]byte(plan)); err != nil {
			t.Fatalf("strict should accept keyword %q, got: %v", kw, err)
		}
	}
}

func layoutPlan(section7Body string) string {
	return "# Plan\n\n## 1. Descripción y alcance\nScope.\n\n" +
		"Tamaño estimado: S (<100 líneas)\nEstrategia de entrega: Single Pull Request\n\n" +
		"## 2. Dependencias previas\nDeps.\n\n## 3. Specs numeradas\nS1.\n\n" +
		"## 4. Contrato de entrada\nInputs.\n\n## 5. Contrato de salida\nOutputs.\n\n" +
		"## 6. Seguridad y resiliencia\nSecurity.\n\n## 7. Archivos afectados\n" + section7Body + "\n"
}

func TestValidateADR0020Layout_TableDriven(t *testing.T) {
	tests := []struct {
		name        string
		section7    string
		wantErr     bool
		errContains string
	}{
		{
			name:        "service file in context root is rejected",
			section7:    "- `internal/chat/compactor.go`",
			wantErr:     true,
			errContains: "ADR 0020 §5 layout violation",
		},
		{
			name:     "types.go in context root is allowed",
			section7: "- `internal/chat/types.go`",
			wantErr:  false,
		},
		{
			name:     "doc.go in context root is allowed",
			section7: "- `internal/chat/doc.go`",
			wantErr:  false,
		},
		{
			name:     "service.go in context root is allowed",
			section7: "- `internal/chat/service.go`",
			wantErr:  false,
		},
		{
			name:     "context own file is allowed (internal/chat/chat.go)",
			section7: "- `internal/chat/chat.go`",
			wantErr:  false,
		},
		{
			name:     "_test.go in context root is allowed",
			section7: "- `internal/chat/compactor_test.go`",
			wantErr:  false,
		},
		{
			name:     "file in capability sub-folder is allowed",
			section7: "- `internal/chat/compaction/compactor.go`",
			wantErr:  false,
		},
		{
			name:     "file in adapters drawer is allowed",
			section7: "- `internal/chat/adapters/bbolt/repository_bbolt.go`",
			wantErr:  false,
		},
		{
			name:     "non-internal path is ignored",
			section7: "- `cmd/pandorx/main.go`",
			wantErr:  false,
		},
		{
			name:     "no Go files in section 7",
			section7: "- `docs/pdd/README.md`",
			wantErr:  false,
		},
		{
			name: "multiple files: one violation detected",
			section7: `- ` + "`internal/chat/types.go`" + `
- ` + "`internal/chat/compactor.go`" + `
- ` + "`internal/chat/adapters/fs/store_fs.go`" + ``,
			wantErr:     true,
			errContains: "ADR 0020 §5 layout violation",
		},
		{
			name: "multiple canonical root files: all pass",
			section7: `- ` + "`internal/chat/types.go`" + `
- ` + "`internal/chat/doc.go`" + `
- ` + "`internal/chat/chat.go`" + `
- ` + "`internal/chat/service.go`" + ``,
			wantErr: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			content := layoutPlan(tc.section7)
			err := ValidateADR0020Layout(content)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tc.errContains != "" && !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("expected error to contain %q, got %q", tc.errContains, err.Error())
				}
			} else if err != nil {
				t.Fatalf("expected no error, got: %v", err)
			}
		})
	}
}

func TestValidatePlanContentStrict_ADR0020Layout(t *testing.T) {
	// Strict mode rejects service files in context root.
	badLayout := layoutPlan("- `internal/chat/compactor.go`")
	if err := ValidatePlanContentStrict([]byte(badLayout)); err == nil {
		t.Fatal("strict should reject ADR 0020 layout violation")
	} else if !strings.Contains(err.Error(), "ADR 0020") {
		t.Fatalf("strict error should mention ADR 0020, got %q", err.Error())
	}
	// Non-strict tolerates the same layout (archived tolerance).
	if err := ValidatePlanContent([]byte(badLayout)); err != nil {
		t.Fatalf("non-strict should tolerate ADR 0020 layout violation, got: %v", err)
	}
	// Strict mode accepts canonical root files.
	goodLayout := layoutPlan("- `internal/chat/types.go`\n- `internal/chat/doc.go`\n- `internal/chat/chat.go`\n- `internal/chat/service.go`\n- `internal/chat/compaction/compactor.go`")
	if err := ValidatePlanContentStrict([]byte(goodLayout)); err != nil {
		t.Fatalf("strict should accept canonical root files, got: %v", err)
	}
}
