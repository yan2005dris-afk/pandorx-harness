// Package kdd compiles Knowledge-Driven Development artifacts from the
// persisted project decisions: one ADR per decision plus the unified
// project-context.md view.
//
// The artifacts live under pdd/context/ so the Planner, Implementer and
// Reviewer agents can read them as binding constraints during every flow.
package kdd

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// constants for the canonical KDD artifact layout (ADR 0020 / KDD RFC).
const (
	// contextDir is the root of the knowledge context artifacts.
	contextDir = "pdd/context"
	// decisionsDir holds the per-decision ADRs.
	decisionsDir = "architecture/decisions"
	// projectContextPath is the unified materialized view.
	projectContextPath = "project-context.md"
	// businessDir holds business/product knowledge.
	businessDir = "business"
	// architectureDir holds technical/architecture knowledge.
	architectureDir = "architecture"
)

// Service compiles KDD artifacts from persisted decisions.
type Service struct {
	writer ArtifactWriter
}

// NewService builds the KDD compile service bound to the given writer.
func NewService(writer ArtifactWriter) *Service {
	return &Service{writer: writer}
}

// CompileArtifacts writes one ADR per decision under
// pdd/context/architecture/decisions/ and the unified
// pdd/context/project-context.md materialized view.
//
// Decisions are written in stage order so the ADR numbering (ADR-0001..)
// follows the init wizard sequence. Decisions without a stage are written
// after the stage decisions, in the order they arrive.
func (s *Service) CompileArtifacts(dir string, decisions []project.Decision) ([]string, error) {
	if dir == "" {
		return nil, fmt.Errorf("kdd: directory is required")
	}

	stageDecisions, unordered := splitByStage(decisions)
	sort.Slice(stageDecisions, func(i, j int) bool {
		ni, _ := project.StageNumber(stageDecisions[i].Stage)
		nj, _ := project.StageNumber(stageDecisions[j].Stage)
		return ni < nj
	})

	// Build ADRs for stage decisions in order, then unordered ones.
	var adrs []string
	var all []project.Decision
	all = append(all, stageDecisions...)
	all = append(all, unordered...)

	var artifacts []string
	for i, d := range all {
		adrID := adrIdentifier(i + 1)
		fileName := adrID + ".md"
		content := compileADR(adrID, d)
		path, err := s.writer.WriteDecisionADR(
			filepath.Join(dir, contextDir, decisionsDir),
			fileName,
			content,
		)
		if err != nil {
			return nil, fmt.Errorf("kdd: write ADR for decision %q: %w", d.ID, err)
		}
		artifacts = append(artifacts, path)
		adrs = append(adrs, fileName)
	}

	// Compile the unified project-context.md materialized view.
	view := compileProjectContext(all)
	if err := s.writer.WriteProjectContext(
		filepath.Join(dir, contextDir),
		view,
	); err != nil {
		return nil, fmt.Errorf("kdd: write project context: %w", err)
	}
	artifacts = append(artifacts, filepath.Join(dir, contextDir, "project-context.md"))

	_ = adrs
	return artifacts, nil
}

// splitByStage separates decisions with a Stage from those without.
func splitByStage(decisions []project.Decision) ([]project.Decision, []project.Decision) {
	var staged, unordered []project.Decision
	for _, d := range decisions {
		if d.Stage != "" {
			staged = append(staged, d)
		} else {
			unordered = append(unordered, d)
		}
	}
	return staged, unordered
}

// adrIdentifier returns the canonical ADR id (ADR-0001, ADR-0002, ...).
func adrIdentifier(n int) string {
	return fmt.Sprintf("ADR-%04d", n)
}

// compileADR renders one decision as an ADR markdown file following the
// canonical format:
//
//	# ADR-000X: <title>
//	- **Estado:** Aceptado
//	- **Decisión:** <option>
//	- **Por Qué (Justificación de Negocio):** <justification>
//	- **Restricción para Agentes de IA (Guardrail):** <guardrails>
//	- **Evidencia:** <evidence>
func compileADR(id string, d project.Decision) string {
	var b strings.Builder

	b.WriteString("# ")
	b.WriteString(id)
	b.WriteString(": ")
	b.WriteString(d.Title)
	b.WriteString("\n\n")
	b.WriteString("- **Estado:** Aceptado\n")
	b.WriteString("- **Etapa:** ")
	b.WriteString(string(d.Stage))
	b.WriteString("\n")
	b.WriteString("- **Decisión:** ")
	b.WriteString(d.Option)
	b.WriteString("\n")

	if d.Justification != "" {
		b.WriteString("- **Por Qué (Justificación de Negocio):** ")
		b.WriteString(d.Justification)
		b.WriteString("\n")
	}

	if len(d.Guardrails) > 0 {
		b.WriteString("- **Restricción para Agentes de IA (Guardrail):**\n")
		for _, g := range d.Guardrails {
			b.WriteString("  - ")
			b.WriteString(g)
			b.WriteString("\n")
		}
	}

	if len(d.Evidence) > 0 {
		b.WriteString("- **Evidencia:**\n")
		for _, e := range d.Evidence {
			b.WriteString("  - ")
			b.WriteString(e)
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString("Generado por `pandorx init` el ")
	b.WriteString(d.UpdatedAt.Format("2 de enero de 2006"))
	b.WriteString(".\n")

	return b.String()
}

// compileProjectContext renders the unified materialized view from all
// decisions. It is the executive summary agents read first; the individual
// ADRs hold the detail.
func compileProjectContext(decisions []project.Decision) string {
	var b strings.Builder

	b.WriteString("# Contexto del proyecto — pandorx\n\n")
	b.WriteString("Este archivo es una **vista materializada compilada** a partir de las\n")
	b.WriteString("decisiones de `pandorx init`. No se edita a mano: se regenera cada vez\n")
	b.WriteString("que el init o el flujo de configuración se ejecuta. Cada decisión tiene\n")
	b.WriteString("su ADR individual en `pdd/context/architecture/decisions/`.\n\n")

	if len(decisions) == 0 {
		b.WriteString("Todavía no hay decisiones registradas. Ejecuta `pandorx init` para inicializar el proyecto.\n")
		return b.String()
	}

	b.WriteString("## Decisiones por etapa\n\n")
	for _, d := range decisions {
		b.WriteString("### ")
		b.WriteString(d.Title)
		if d.Stage != "" {
			b.WriteString(" (")
			b.WriteString(string(d.Stage))
			b.WriteString(")")
		}
		b.WriteString("\n\n")
		b.WriteString("- **Procedencia:** ")
		b.WriteString(string(d.Source))
		b.WriteString("\n")
		b.WriteString("- **Decisión:** ")
		b.WriteString(d.Option)
		b.WriteString("\n")
		if d.Justification != "" {
			b.WriteString("- **Justificación:** ")
			b.WriteString(d.Justification)
			b.WriteString("\n")
		}
		if len(d.Guardrails) > 0 {
			b.WriteString("- **Guardrails:** ")
			b.WriteString(strings.Join(d.Guardrails, "; "))
			b.WriteString("\n")
		}
		if len(d.Content) > 0 {
			b.WriteString("- **Contenido:** ")
			b.WriteString(d.Content)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## Guardrails activos\n\n")
	hasGuardrails := false
	for _, d := range decisions {
		for _, g := range d.Guardrails {
			hasGuardrails = true
			b.WriteString("- ")
			b.WriteString(g)
			b.WriteString("  (decisión: ")
			b.WriteString(d.Title)
			b.WriteString(")\n")
		}
	}
	if !hasGuardrails {
		b.WriteString("Ningún guardrail definido aún. Los agentes no tienen restricciones de negocio vinculantes más allá del código.\n")
	}

	b.WriteString("\n---\n")
	b.WriteString("Generado automáticamente por `pandorx init` el ")
	b.WriteString(time.Now().Format("2 de enero de 2006"))
	b.WriteString(".\n")

	return b.String()
}
