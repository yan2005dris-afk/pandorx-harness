package run_flow

import (
	"strings"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// TestTheReviewPromptCarriesTheMandateOfTheLens proves that the mandate
// reaches the reviewer, and not only the name of the lens.
func TestTheReviewPromptCarriesTheMandateOfTheLens(t *testing.T) {
	rc := renderContext{
		Task:        "a task",
		Lens:        orchestration.LensSpecsContract,
		LensMandate: orchestration.LensSpecsContract.Mandate(),
	}
	m := rc.toMap()
	if m["lens"] != "specs-contract" {
		t.Fatalf("lens = %q", m["lens"])
	}
	if m["lens_mandate"] == "" {
		t.Fatal("the mandate did not reach the render context")
	}
	if !strings.Contains(m["lens_mandate"], "behavior-neutral") {
		t.Fatalf("the mandate of specs-contract does not mention the behavior-neutral check: %q", m["lens_mandate"])
	}
	for _, template := range []string{"Review {{lens}}.", "Mandate: {{ lens_mandate }}"} {
		prompt, err := renderReviewPrompt(template, rc)
		if err != nil {
			t.Fatalf("render review prompt: %v", err)
		}
		if strings.Count(prompt, rc.LensMandate) != 1 {
			t.Fatalf("rendered prompt should include the mandate once: %s", prompt)
		}
		for _, phrase := range []string{"passed", "failed", "not_run", "inconclusive", "logs", "irrelevant evidence", "rerun or human decision"} {
			if !strings.Contains(prompt, phrase) {
				t.Errorf("review prompt missing %q", phrase)
			}
		}
	}
}
