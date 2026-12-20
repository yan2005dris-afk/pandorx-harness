package lineage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCanonicalExampleFlowsEnforceImplementerPDDContract(t *testing.T) {
	// Look up repository root by locating go.mod.
	root := "../../.."
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		root = "."
	}

	exampleFlows := []string{
		"examples/agy-flow/plan.yaml",
		"examples/claude-flow/plan.yaml",
		"examples/codex-flow/plan.yaml",
		"examples/frontend-flow/plan.yaml",
		"examples/hybrid-flow/plan.yaml",
	}

	for _, rel := range exampleFlows {
		path := filepath.Join(root, rel)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("could not read example flow %s: %v", rel, err)
		}

		spec, err := ParseFlowSpec(data)
		if err != nil {
			t.Fatalf("failed to parse flow %s: %v", rel, err)
		}

		if err := spec.Validate(); err != nil {
			t.Fatalf("flow %s validation failed: %v", rel, err)
		}

		var implementerStep *StepSpec
		for i := range spec.Steps {
			if strings.EqualFold(spec.Steps[i].Role, "implementer") {
				implementerStep = &spec.Steps[i]
				break
			}
		}

		if implementerStep == nil {
			t.Fatalf("flow %s has no implementer step", rel)
		}

		requiredPhrases := []string{
			"Strict Fidelity",
			"TDD Discipline",
			"Evidence Output",
			"# Apply — {{task}}",
			"## Specs cubiertas",
			"## Archivos",
			"## Verificación",
			"## Decisiones",
		}

		for _, phrase := range requiredPhrases {
			if !strings.Contains(implementerStep.PromptTemplate, phrase) {
				t.Errorf("flow %s implementer prompt template missing required PDD phrase: %q", rel, phrase)
			}
		}
	}
}
