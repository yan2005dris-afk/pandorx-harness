package domain_test

import (
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
)

func TestValidateReviewArtifact_ValidApproved(t *testing.T) {
	content := `# Review — deterministic-pdd-reviewer

## Dictamen
approved

## Specs
- S1 ✅ — validador estructural de review.md implementado
- S2 ✅ — validador cruzado implementado
- S3 ✅ — CLI implementado
- S4 ✅ — tests unitarios exhaustivos

## Verificación observada
- go test -v ./internal/pdd/... → ok
`

	report, err := domain.ValidateReviewArtifact(content)
	if err != nil {
		t.Fatalf("expected valid review artifact, got error: %v", err)
	}

	if report.WorkItem != "deterministic-pdd-reviewer" {
		t.Errorf("expected WorkItem 'deterministic-pdd-reviewer', got %q", report.WorkItem)
	}
	if report.Dictamen != "approved" {
		t.Errorf("expected Dictamen 'approved', got %q", report.Dictamen)
	}
	if len(report.Specs) != 4 {
		t.Fatalf("expected 4 specs, got %d", len(report.Specs))
	}
	if report.Specs[0].ID != "S1" || !report.Specs[0].Passed {
		t.Errorf("expected S1 passed, got %+v", report.Specs[0])
	}
	if !strings.Contains(report.Verification, "go test") {
		t.Errorf("expected verification text, got %q", report.Verification)
	}
}

func TestValidateReviewArtifact_ValidCorrectionRequiredWithFindings(t *testing.T) {
	content := `# Review — sample-feature

## Dictamen
correction_required

## Specs
- S1 ✅ — ok
- S2 ❌ — ver F1

## Findings
### F1 — Location missing in error output (blocker)
- **Dónde:** internal/sample/sample.go:42
- **Spec:** S2
- **Qué:** Missing location
- **Por qué importa:** Debugging becomes hard
- **Corrección sugerida:** Add line info

## Verificación observada
- go test ./... → failed on TestSample
`

	report, err := domain.ValidateReviewArtifact(content)
	if err != nil {
		t.Fatalf("expected valid review artifact with findings, got error: %v", err)
	}

	if report.Dictamen != "correction_required" {
		t.Errorf("expected Dictamen 'correction_required', got %q", report.Dictamen)
	}
	if len(report.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(report.Findings))
	}
	f := report.Findings[0]
	if f.Location != "internal/sample/sample.go:42" {
		t.Errorf("expected Location 'internal/sample/sample.go:42', got %q", f.Location)
	}
	if f.Spec != "S2" {
		t.Errorf("expected Spec 'S2', got %q", f.Spec)
	}
}

func TestValidateReviewArtifact_ValidEscalated(t *testing.T) {
	content := `# Review — complex-feature

## Dictamen
escalated

## Specs
- S1 ❌ — timeout on boundary test

## Verificación observada
- go test ./... → timeout
`

	report, err := domain.ValidateReviewArtifact(content)
	if err != nil {
		t.Fatalf("expected valid review artifact for escalated, got error: %v", err)
	}
	if report.Dictamen != "escalated" {
		t.Errorf("expected escalated, got %q", report.Dictamen)
	}
}

func TestValidateReviewArtifact_TableDrivenFailures(t *testing.T) {
	cases := []struct {
		name        string
		content     string
		errContains string
	}{
		{
			name:        "empty content",
			content:     "",
			errContains: "empty",
		},
		{
			name: "missing header",
			content: `## Dictamen
approved

## Specs
- S1 ✅

## Verificación observada
- ok
`,
			errContains: "missing header",
		},
		{
			name: "invalid dictamen value",
			content: `# Review — test-feature

## Dictamen
rejected

## Specs
- S1 ✅

## Verificación observada
- ok
`,
			errContains: "invalid dictamen",
		},
		{
			name: "missing dictamen section",
			content: `# Review — test-feature

## Specs
- S1 ✅

## Verificación observada
- ok
`,
			errContains: "missing '## Dictamen'",
		},
		{
			name: "missing specs section",
			content: `# Review — test-feature

## Dictamen
approved

## Verificación observada
- ok
`,
			errContains: "missing '## Specs'",
		},
		{
			name: "empty specs list",
			content: `# Review — test-feature

## Dictamen
approved

## Specs

## Verificación observada
- ok
`,
			errContains: "at least one spec",
		},
		{
			name: "correction_required without findings section",
			content: `# Review — test-feature

## Dictamen
correction_required

## Specs
- S1 ❌

## Verificación observada
- ok
`,
			errContains: "missing '## Findings'",
		},
		{
			name: "correction_required with empty findings",
			content: `# Review — test-feature

## Dictamen
correction_required

## Specs
- S1 ❌

## Findings

## Verificación observada
- ok
`,
			errContains: "at least one finding",
		},
		{
			name: "correction_required finding missing location",
			content: `# Review — test-feature

## Dictamen
correction_required

## Specs
- S1 ❌

## Findings
### F1 — broken logic
- **Spec:** S1
- **Qué:** Something broke

## Verificación observada
- ok
`,
			errContains: "missing location",
		},
		{
			name: "correction_required finding missing spec",
			content: `# Review — test-feature

## Dictamen
correction_required

## Specs
- S1 ❌

## Findings
### F1 — broken logic
- **Dónde:** pkg/test.go:10
- **Qué:** Something broke

## Verificación observada
- ok
`,
			errContains: "missing spec",
		},
		{
			name: "missing verification observed section",
			content: `# Review — test-feature

## Dictamen
approved

## Specs
- S1 ✅
`,
			errContains: "missing '## Verificación observada'",
		},
		{
			name: "empty verification observed section",
			content: `# Review — test-feature

## Dictamen
approved

## Specs
- S1 ✅

## Verificación observada
`,
			errContains: "empty '## Verificación observada'",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := domain.ValidateReviewArtifact(tc.content)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.errContains)
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.errContains)) {
				t.Errorf("expected error to contain %q, got %q", tc.errContains, err.Error())
			}
		})
	}
}

func TestValidateCrossItemReview_Success(t *testing.T) {
	planContent := `# Plan — Test
## 3. Specs numeradas
- **S1:** first spec
- **S2:** second spec
`
	applyContent := `# Apply — Test
### S1
Done.
### S2
Done.
`
	reviewContent := `# Review — Test
## Dictamen
approved

## Specs
- S1 ✅ — done
- S2 ✅ — done

## Verificación observada
- tests pass
`

	err := domain.ValidateCrossItemReview(planContent, applyContent, reviewContent)
	if err != nil {
		t.Fatalf("expected cross validation to succeed, got: %v", err)
	}
}

func TestValidateCrossItemReview_WithoutApply(t *testing.T) {
	planContent := `# Plan — Test
## 3. Specs numeradas
- **S1:** first spec
- **S2:** second spec
`
	reviewContent := `# Review — Test
## Dictamen
approved

## Specs
- S1 ✅ — done
- S2 ✅ — done

## Verificación observada
- tests pass
`

	err := domain.ValidateCrossItemReview(planContent, "", reviewContent)
	if err != nil {
		t.Fatalf("expected cross validation without apply to succeed, got: %v", err)
	}
}

func TestValidateCrossItemReview_MissingInReview(t *testing.T) {
	planContent := `# Plan — Test
## 3. Specs numeradas
- **S1:** first spec
- **S2:** second spec
`
	applyContent := `# Apply — Test
### S1
Done.
### S2
Done.
`
	reviewContent := `# Review — Test
## Dictamen
approved

## Specs
- S1 ✅ — done

## Verificación observada
- tests pass
`

	err := domain.ValidateCrossItemReview(planContent, applyContent, reviewContent)
	if err == nil {
		t.Fatal("expected error for missing spec in review, got nil")
	}
	if !strings.Contains(err.Error(), "S2") {
		t.Errorf("expected error to mention missing spec S2, got: %v", err)
	}
}

func TestValidateCrossItemReview_MissingInApply(t *testing.T) {
	planContent := `# Plan — Test
## 3. Specs numeradas
- **S1:** first spec
- **S2:** second spec
`
	applyContent := `# Apply — Test
### S1
Done.
`
	reviewContent := `# Review — Test
## Dictamen
approved

## Specs
- S1 ✅ — done
- S2 ✅ — done

## Verificación observada
- tests pass
`

	err := domain.ValidateCrossItemReview(planContent, applyContent, reviewContent)
	if err == nil {
		t.Fatal("expected error for missing spec in apply, got nil")
	}
	if !strings.Contains(err.Error(), "S2") {
		t.Errorf("expected error to mention missing spec S2 in apply, got: %v", err)
	}
}

func TestValidateReviewArtifact_ExtractsAdversarial(t *testing.T) {
	content := `# Review — pbt-feature

## Dictamen
approved

## Specs
- S1 ✅ — generators implemented

## Adversarial
- pandorx test properties ./internal/shared/platform/pbt/... --iterations=200 --seed=42 → PASS (100 checks)

## Verificación observada
- go test ./... → ok
`
	report, err := domain.ValidateReviewArtifact(content)
	if err != nil {
		t.Fatalf("expected valid review artifact, got: %v", err)
	}
	if !strings.Contains(report.Adversarial, "pandorx test properties") {
		t.Errorf("expected Adversarial section to be populated, got %q", report.Adversarial)
	}
}

func TestValidateCrossItemReview_AdversarialInvariants(t *testing.T) {
	planWithInvariants := `# Plan — PBT
## 3. Specs numeradas
- **S1:** Implementar serialización con invariante de roundtrip e idempotencia.
`
	t.Run("fails when plan declares universal invariants and review lacks Adversarial section", func(t *testing.T) {
		reviewWithoutAdversarial := `# Review — PBT
## Dictamen
approved

## Specs
- S1 ✅ — done

## Verificación observada
- go test ./... → ok
`
		err := domain.ValidateCrossItemReview(planWithInvariants, "", reviewWithoutAdversarial)
		if err == nil {
			t.Fatal("expected error when plan declares universal invariants but review lacks ## Adversarial")
		}
		if !strings.Contains(strings.ToLower(err.Error()), "adversarial") {
			t.Errorf("expected error to mention adversarial section, got: %v", err)
		}
	})

	t.Run("fails when Adversarial section lacks verifiable property evidence", func(t *testing.T) {
		reviewVagueAdversarial := `# Review — PBT
## Dictamen
approved

## Specs
- S1 ✅ — done

## Adversarial
- Todo parece bien sin pruebas adicionales.

## Verificación observada
- go test ./... → ok
`
		err := domain.ValidateCrossItemReview(planWithInvariants, "", reviewVagueAdversarial)
		if err == nil {
			t.Fatal("expected error when ## Adversarial lacks verifiable property or counterexample evidence")
		}
	})

	t.Run("succeeds when Adversarial section cites property test execution and iterations/seed", func(t *testing.T) {
		reviewWithEvidence := `# Review — PBT
## Dictamen
approved

## Specs
- S1 ✅ — done

## Adversarial
- Ejecutado: pandorx test properties ./internal/shared/platform/pbt/... --iterations=100 --seed=12345 → PASS (roundtrip & idempotence verified)

## Verificación observada
- go test ./... → ok
`
		err := domain.ValidateCrossItemReview(planWithInvariants, "", reviewWithEvidence)
		if err != nil {
			t.Fatalf("expected cross validation with adversarial evidence to succeed, got: %v", err)
		}
	})
}
