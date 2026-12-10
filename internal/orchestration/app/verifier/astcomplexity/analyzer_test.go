package astcomplexity

import (
	"testing"
)

func TestAnalyzeSource_SimpleFunction(t *testing.T) {
	src := []byte(`package testpkg

func Simple() int {
	return 42
}
`)

	metrics, err := AnalyzeSource("test.go", src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(metrics) != 1 {
		t.Fatalf("expected 1 function, got %d", len(metrics))
	}

	m := metrics[0]
	if m.Name != "Simple" {
		t.Errorf("expected name Simple, got %s", m.Name)
	}
	if m.Cyclomatic != 1 {
		t.Errorf("expected cyclomatic 1, got %d", m.Cyclomatic)
	}
	if m.Cognitive != 0 {
		t.Errorf("expected cognitive 0, got %d", m.Cognitive)
	}
	if m.LOC != 3 {
		t.Errorf("expected LOC 3, got %d", m.LOC)
	}
	if m.MaxNesting != 0 {
		t.Errorf("expected nesting 0, got %d", m.MaxNesting)
	}
}

func TestAnalyzeSource_ComplexBranching(t *testing.T) {
	src := []byte(`package testpkg

func Complex(x, y int, cond bool) string {
	if cond && x > 0 { // cyclomatic +2 (if + &&), cognitive +1 (if) + 1 (&&) = +2
		for i := 0; i < x; i++ { // cyclomatic +1, cognitive +2 (for with nesting 1)
			if y > 10 { // cyclomatic +1, cognitive +3 (if with nesting 2)
				return "deep"
			}
		}
	} else { // cognitive +1
		switch x { // cyclomatic +0, cognitive +1
		case 1, 2: // cyclomatic +2
			return "one or two"
		default:
			return "other"
		}
	}
	return "done"
}
`)

	metrics, err := AnalyzeSource("complex.go", src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(metrics) != 1 {
		t.Fatalf("expected 1 function, got %d", len(metrics))
	}

	m := metrics[0]
	// Base (1) + if (1) + && (1) + for (1) + if (1) + case 1,2 (2) = 7
	if m.Cyclomatic != 7 {
		t.Errorf("expected cyclomatic 7, got %d", m.Cyclomatic)
	}

	// Cognitive:
	// if cond && x > 0 -> 1 (if) + 1 (&&) = 2
	// for (nesting 1) -> 1 + 1 = 2
	// if y > 10 (nesting 2) -> 1 + 2 = 3
	// else -> 1
	// switch (nesting 1) -> 1 + 1 = 2
	// Total cognitive: 2 + 2 + 3 + 1 + 2 = 10
	if m.Cognitive != 10 {
		t.Errorf("expected cognitive 10, got %d", m.Cognitive)
	}

	if m.MaxNesting != 3 {
		t.Errorf("expected max nesting 3, got %d", m.MaxNesting)
	}
}

func TestAnalyzeSource_MethodReceiver(t *testing.T) {
	src := []byte(`package testpkg

type Calculator struct{}

func (c *Calculator) Add(a, b int) int {
	return a + b
}
`)

	metrics, err := AnalyzeSource("calc.go", src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(metrics) != 1 {
		t.Fatalf("expected 1 metric, got %d", len(metrics))
	}

	if metrics[0].Name != "(*Calculator).Add" {
		t.Errorf("expected (*Calculator).Add, got %s", metrics[0].Name)
	}
}
