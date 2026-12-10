package kdd

import (
	"strings"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// stubWriter captures what the service writes, in memory.
type stubWriter struct {
	adrs     map[string]string // fileName -> content
	context  string
	contexts int
}

func newStubWriter() *stubWriter {
	return &stubWriter{adrs: map[string]string{}}
}

func (s *stubWriter) WriteDecisionADR(dir string, fileName string, content string) (string, error) {
	if s.adrs == nil {
		s.adrs = map[string]string{}
	}
	s.adrs[fileName] = content
	return fileName, nil
}

func (s *stubWriter) WriteProjectContext(dir string, content string) error {
	s.context = content
	s.contexts++
	return nil
}

func TestServiceCompileArtifactsWritesOneAdrPerDecision(t *testing.T) {
	writer := newStubWriter()
	service := NewService(writer)

	decisions := []project.Decision{
		{
			ID:            "stage:01",
			Category:      project.CategoryDecision,
			Stage:         project.StageSystemNature,
			Title:         "Backend API",
			Option:        "B",
			Content:       "The system serves other systems.",
			Source:        project.ProvenanceUser,
			Justification: "The project is a headless service for platform integration.",
			Guardrails: []string{
				"Never expose the database directly to the client",
			},
		},
		{
			ID:            "stage:04",
			Category:      project.CategoryDecision,
			Stage:         project.StageDataArchitecture,
			Title:         "Relational database",
			Option:        "A",
			Content:       "PostgreSQL with transactional isolation.",
			Source:        project.ProvenanceUser,
			Justification: "Financial records must never be partially written.",
			Guardrails: []string{
				"Never remove transactional isolation",
				"Never rename transaction_id to payment_ref",
			},
		},
		{
			ID:       "note-1",
			Category: project.CategoryPattern,
			Title:    "Naming convention",
			Content:  "Use snake_case for database columns.",
			Source:   project.ProvenanceUser,
		},
	}

	if _, err := service.CompileArtifacts(t.TempDir(), decisions); err != nil {
		t.Fatalf("CompileArtifacts: %v", err)
	}

	// Two stage decisions + one unordered = three ADRs.
	if len(writer.adrs) != 3 {
		t.Fatalf("expected 3 ADRs, got %d: %v", len(writer.adrs), writer.adrs)
	}

	// ADRs are named ADR-0001.md .. ADR-0003.md in stage order.
	for i := 1; i <= 3; i++ {
		name := adrIdentifier(i) + ".md"
		if _, ok := writer.adrs[name]; !ok {
			t.Fatalf("expected ADR %q to be written", name)
		}
	}

	// Stage decisions come first: ADR-0001 = system_nature, ADR-0002 = data_architecture.
	if !strings.Contains(writer.adrs["ADR-0001.md"], "# ADR-0001: Backend API") {
		t.Errorf("ADR-0001 should be the system_nature decision:\n%s", writer.adrs["ADR-0001.md"])
	}
	if !strings.Contains(writer.adrs["ADR-0002.md"], "# ADR-0002: Relational database") {
		t.Errorf("ADR-0002 should be the data_architecture decision:\n%s", writer.adrs["ADR-0002.md"])
	}

	// Guardrails and justification are included.
	if !strings.Contains(writer.adrs["ADR-0001.md"], "headless service for platform integration") {
		t.Errorf("justification missing from ADR-0001:\n%s", writer.adrs["ADR-0001.md"])
	}
	if !strings.Contains(writer.adrs["ADR-0002.md"], "Never rename transaction_id to payment_ref") {
		t.Errorf("guardrail missing from ADR-0002:\n%s", writer.adrs["ADR-0002.md"])
	}

	// The unordered pattern decision is ADR-0003.
	if !strings.Contains(writer.adrs["ADR-0003.md"], "# ADR-0003: Naming convention") {
		t.Errorf("ADR-0003 should be the unordered decision:\n%s", writer.adrs["ADR-0003.md"])
	}
}

func TestServiceCompileArtifactsWritesProjectContext(t *testing.T) {
	writer := newStubWriter()
	service := NewService(writer)

	decisions := []project.Decision{
		{
			ID:         "stage:01",
			Category:   project.CategoryDecision,
			Stage:      project.StageSystemNature,
			Title:      "Backend API",
			Option:     "B",
			Content:    "The system serves other systems.",
			Source:     project.ProvenanceUser,
			Guardrails: []string{"Never expose the database directly"},
		},
	}

	if _, err := service.CompileArtifacts(t.TempDir(), decisions); err != nil {
		t.Fatalf("CompileArtifacts: %v", err)
	}

	if writer.contexts != 1 {
		t.Fatalf("expected project context to be written once, got %d", writer.contexts)
	}
	if !strings.Contains(writer.context, "# Contexto del proyecto — pandorx") {
		t.Errorf("project context missing title:\n%s", writer.context)
	}
	if !strings.Contains(writer.context, "Backend API") {
		t.Errorf("project context missing decision title:\n%s", writer.context)
	}
	if !strings.Contains(writer.context, "Never expose the database directly") {
		t.Errorf("project context missing guardrail:\n%s", writer.context)
	}
	if !strings.Contains(writer.context, "pdd/context/architecture/decisions/") {
		t.Errorf("project context should reference ADRs:\n%s", writer.context)
	}
}

func TestServiceCompileArtifactsNoDecisions(t *testing.T) {
	writer := newStubWriter()
	service := NewService(writer)

	if _, err := service.CompileArtifacts(t.TempDir(), nil); err != nil {
		t.Fatalf("CompileArtifacts with no decisions: %v", err)
	}

	if len(writer.adrs) != 0 {
		t.Fatalf("expected no ADRs, got %d", len(writer.adrs))
	}
	if !strings.Contains(writer.context, "Todavía no hay decisiones registradas") {
		t.Errorf("project context should say no decisions:\n%s", writer.context)
	}
}

// TestServiceCompileArtifactsRendersGuardrailsIntactAndPreservesCount covers
// S3 and S4 for both the per-decision ADR and the unified project-context.md:
// guardrails containing commas are rendered intact in a single bullet, no
// second bullet starts with the text after the comma, and the number of
// rendered guardrail bullets equals the number of registered guardrails.
func TestServiceCompileArtifactsRendersGuardrailsIntactAndPreservesCount(t *testing.T) {
	tests := []struct {
		name               string
		guardrails         []string
		wantADRBullets     []string
		wantContextBullets []string
		forbiddenFragments []string
	}{
		{
			name: "S3: single guardrail with comma is intact in ADR and project-context.md",
			guardrails: []string{
				"primero se mide con métricas de latencia y tasa de error, y después se decide",
			},
			wantADRBullets: []string{
				"  - primero se mide con métricas de latencia y tasa de error, y después se decide",
			},
			wantContextBullets: []string{
				"- primero se mide con métricas de latencia y tasa de error, y después se decide  (decisión: MVP acotado)",
			},
			forbiddenFragments: []string{
				"- y después",
				"-  y después",
			},
		},
		{
			name: "S4: multiple guardrails with commas preserve exact bullet count in ADR and project-context.md",
			guardrails: []string{
				"primero se mide con métricas de latencia y tasa de error, y después se decide",
				"nunca exponer la base de datos directamente, ni siquiera en lecturas internas",
				"toda migración debe ser reversible, probada en local y documentada",
			},
			wantADRBullets: []string{
				"  - primero se mide con métricas de latencia y tasa de error, y después se decide",
				"  - nunca exponer la base de datos directamente, ni siquiera en lecturas internas",
				"  - toda migración debe ser reversible, probada en local y documentada",
			},
			wantContextBullets: []string{
				"- primero se mide con métricas de latencia y tasa de error, y después se decide  (decisión: MVP acotado)",
				"- nunca exponer la base de datos directamente, ni siquiera en lecturas internas  (decisión: MVP acotado)",
				"- toda migración debe ser reversible, probada en local y documentada  (decisión: MVP acotado)",
			},
			forbiddenFragments: []string{
				"- y después",
				"-  y después",
				"- ni siquiera",
				"-  ni siquiera",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			writer := newStubWriter()
			service := NewService(writer)

			decisions := []project.Decision{
				{
					ID:         "stage:02",
					Category:   project.CategoryDecision,
					Stage:      project.StageScopeMVP,
					Title:      "MVP acotado",
					Option:     "A",
					Content:    "Alcance cerrado de la primera entrega.",
					Source:     project.ProvenanceUser,
					Guardrails: tt.guardrails,
				},
			}

			if _, err := service.CompileArtifacts(t.TempDir(), decisions); err != nil {
				t.Fatalf("CompileArtifacts: %v", err)
			}

			adr := writer.adrs["ADR-0001.md"]
			for _, want := range tt.wantADRBullets {
				if !strings.Contains(adr, want) {
					t.Errorf("expected bullet %q in ADR-0001.md:\n%s", want, adr)
				}
			}
			for _, forbidden := range tt.forbiddenFragments {
				if strings.Contains(adr, forbidden) {
					t.Errorf("unexpected split bullet %q in ADR-0001.md:\n%s", forbidden, adr)
				}
			}
			if gotADRCount := countADRGuardrailBullets(adr); gotADRCount != len(tt.guardrails) {
				t.Errorf("ADR guardrail bullet count = %d, want %d\nADR:\n%s",
					gotADRCount, len(tt.guardrails), adr)
			}

			ctxView := writer.context
			for _, want := range tt.wantContextBullets {
				if !strings.Contains(ctxView, want) {
					t.Errorf("expected bullet %q in project-context.md:\n%s", want, ctxView)
				}
			}
			for _, forbidden := range tt.forbiddenFragments {
				if strings.Contains(ctxView, forbidden) {
					t.Errorf("unexpected split bullet %q in project-context.md:\n%s", forbidden, ctxView)
				}
			}
			if gotCtxCount := countProjectContextGuardrailBullets(ctxView); gotCtxCount != len(tt.guardrails) {
				t.Errorf("project-context.md guardrail bullet count = %d, want %d\nproject-context.md:\n%s",
					gotCtxCount, len(tt.guardrails), ctxView)
			}
		})
	}
}

// countADRGuardrailBullets counts the "  - " bullets under the guardrail
// section of a rendered ADR.
func countADRGuardrailBullets(adr string) int {
	const header = "- **Restricción para Agentes de IA (Guardrail):**\n"
	idx := strings.Index(adr, header)
	if idx < 0 {
		return 0
	}
	rest := adr[idx+len(header):]
	count := 0
	for _, line := range strings.Split(rest, "\n") {
		if strings.HasPrefix(line, "  - ") {
			count++
		} else {
			break
		}
	}
	return count
}

// countProjectContextGuardrailBullets counts the "- " bullets under the
// "## Guardrails activos" section of project-context.md.
func countProjectContextGuardrailBullets(ctxView string) int {
	const header = "## Guardrails activos\n\n"
	idx := strings.Index(ctxView, header)
	if idx < 0 {
		return 0
	}
	rest := ctxView[idx+len(header):]
	count := 0
	for _, line := range strings.Split(rest, "\n") {
		if strings.HasPrefix(line, "- ") {
			count++
		} else {
			break
		}
	}
	return count
}
