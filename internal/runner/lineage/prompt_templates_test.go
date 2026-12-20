package lineage

import (
	"strings"
	"testing"
)

func TestDefaultImplementerPromptTemplateEnforcesPDDContract(t *testing.T) {
	tmpl := DefaultImplementerPromptTemplate

	requiredSubstrings := []string{
		"Implementer",
		"Strict Fidelity",
		"TDD Discipline",
		"ADR 0020 Layout Invariant",
		"Auto-Education and Web Research",
		"Evidence Output",
		"# Apply — {{task}}",
		"## Specs cubiertas",
		"## Archivos",
		"## Verificación",
		"## Decisiones",
		"Approved Plan:",
		"{{previous_output}}",
	}

	for _, sub := range requiredSubstrings {
		if !strings.Contains(tmpl, sub) {
			t.Errorf("DefaultImplementerPromptTemplate missing required substring: %q", sub)
		}
	}
}

func TestDefaultImplementerPromptTemplateContainsAutoEducationRule(t *testing.T) {
	tmpl := DefaultImplementerPromptTemplate

	autoEducationPhrases := []string{
		"Auto-Education and Web Research",
		"do NOT guess",
		"remember_knowledge",
		"A finding without a source is an opinion, not evidence",
	}

	for _, phrase := range autoEducationPhrases {
		if !strings.Contains(tmpl, phrase) {
			t.Errorf("DefaultImplementerPromptTemplate missing auto-education phrase: %q", phrase)
		}
	}
}

func TestDefaultImplementerCorrectionPromptTemplate(t *testing.T) {
	tmpl := DefaultImplementerCorrectionPromptTemplate

	requiredSubstrings := []string{
		"Implementer correcting review findings",
		"Review findings to correct:",
		"{{reviewer_findings}}",
		"{{previous_diff}}",
		"{{previous_output}}",
		"Apply report format",
	}

	for _, sub := range requiredSubstrings {
		if !strings.Contains(tmpl, sub) {
			t.Errorf("DefaultImplementerCorrectionPromptTemplate missing required substring: %q", sub)
		}
	}
}

func TestDefaultImplementerPromptTemplateContainsPreflightAndMemoryRule(t *testing.T) {
	tmpl := DefaultImplementerPromptTemplate

	requiredPhrases := []string{
		"Preflight Verification and Orchestrator Questions",
		"search_memory",
		"search_knowledge",
		"## Preguntas al Orquestador",
	}

	for _, phrase := range requiredPhrases {
		if !strings.Contains(tmpl, phrase) {
			t.Errorf("DefaultImplementerPromptTemplate missing preflight/memory phrase: %q", phrase)
		}
	}
}
