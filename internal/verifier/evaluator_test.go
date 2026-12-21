package verifier

import (
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

func TestEvaluate_Thresholds(t *testing.T) {
	th := DefaultThresholds()

	// Clean function
	clean := FuncMetrics{
		Name:       "CleanFunc",
		Filename:   "service.go",
		Line:       10,
		Cyclomatic: 3,
		Cognitive:  2,
		LOC:        15,
		MaxNesting: 1,
	}
	findings := EvaluateComplexity(clean, th)
	if len(findings) != 0 {
		t.Errorf("expected 0 findings, got %d", len(findings))
	}

	// Warning level function
	warnFunc := FuncMetrics{
		Name:       "WarnFunc",
		Filename:   "service.go",
		Line:       50,
		Cyclomatic: 11, // Warn is 10
		Cognitive:  13, // Warn is 12
		LOC:        45, // Warn is 40
		MaxNesting: 3,  // Warn is 3
	}
	findings = EvaluateComplexity(warnFunc, th)
	if len(findings) != 4 {
		t.Fatalf("expected 4 findings, got %d", len(findings))
	}
	for _, f := range findings {
		if f.Lens != orchestration.LensComplexityClarity {
			t.Errorf("expected lens %s, got %s", orchestration.LensComplexityClarity, f.Lens)
		}
		if f.Severity != orchestration.SeverityMinor {
			t.Errorf("expected severity minor, got %s", f.Severity)
		}
	}

	// Blocking level function
	blockFunc := FuncMetrics{
		Name:       "BlockFunc",
		Filename:   "service.go",
		Line:       120,
		Cyclomatic: 16, // Block is 15
		Cognitive:  20, // Block is 15
		LOC:        80, // Block is 60
		MaxNesting: 5,  // Block is 4
	}
	findings = EvaluateComplexity(blockFunc, th)
	if len(findings) != 4 {
		t.Fatalf("expected 4 findings, got %d", len(findings))
	}
	for _, f := range findings {
		if f.Severity != orchestration.SeverityMajor {
			t.Errorf("expected severity major, got %s", f.Severity)
		}
	}
}
