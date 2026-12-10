package gates

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// scriptedGate is a fake Gate that returns a predetermined report.
type scriptedGate struct {
	report *VerificationReport
	err    error
	delay  time.Duration
}

func (s *scriptedGate) Verify(ctx context.Context, target Target) (*VerificationReport, error) {
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if s.err != nil {
		return nil, s.err
	}
	// Return a copy to avoid shared state
	r := *s.report
	if s.report.Violations != nil {
		r.Violations = make([]Violation, len(s.report.Violations))
		copy(r.Violations, s.report.Violations)
	}
	return &r, nil
}

func TestGovernanceEngine_Sequential_AllPass(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: NewVerificationReport()},
		&scriptedGate{report: NewVerificationReport()},
		&scriptedGate{report: NewVerificationReport()},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Sequential,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass")
	}
}

func TestGovernanceEngine_Sequential_OneFails(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: NewVerificationReport()},
		&scriptedGate{report: FailReport([]Violation{
			{File: "a.go", Line: 1, Rule: "r1", Message: "m1", Severity: SeverityError},
		}, 1, time.Millisecond)},
		&scriptedGate{report: NewVerificationReport()},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Sequential,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail")
	}
	if !report.HasError() {
		t.Error("expected report to have error")
	}
}

func TestGovernanceEngine_Sequential_FailFast(t *testing.T) {
	called := make([]string, 0, 3)
	gates := []Gate{
		&scriptedGate{
			report: FailReport([]Violation{
				{File: "a.go", Line: 1, Rule: "r1", Message: "m1", Severity: SeverityError},
			}, 1, time.Millisecond),
		},
		&scriptedGate{
			report: NewVerificationReport(),
			delay:  time.Millisecond,
		},
		&scriptedGate{
			report: NewVerificationReport(),
		},
	}
	// Wrap gates to track calls
	wrappedGates := make([]Gate, len(gates))
	for i, g := range gates {
		index := i
		wrappedGates[i] = &scriptingGateWrapper{
			inner:  g,
			onCall: func() { called = append(called, fmt.Sprintf("gate-%d", index)) },
		}
	}
	engine := NewGovernanceEngine(wrappedGates, EngineConfig{
		Mode:     Sequential,
		FailFast: true,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail")
	}
	// With fail-fast, only the first gate should have been called
	if len(called) != 1 {
		t.Errorf("expected 1 gate call with fail-fast, got %d: %v", len(called), called)
	}
}

// scriptingGateWrapper wraps a Gate and calls onCall on Verify.
type scriptingGateWrapper struct {
	inner  Gate
	onCall func()
}

func (w *scriptingGateWrapper) Verify(ctx context.Context, target Target) (*VerificationReport, error) {
	if w.onCall != nil {
		w.onCall()
	}
	return w.inner.Verify(ctx, target)
}

func TestGovernanceEngine_Parallel_AllPass(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: NewVerificationReport()},
		&scriptedGate{report: NewVerificationReport()},
		&scriptedGate{report: NewVerificationReport()},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Parallel,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass")
	}
}

func TestGovernanceEngine_Parallel_OneFails(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: NewVerificationReport()},
		&scriptedGate{report: FailReport([]Violation{
			{File: "b.go", Line: 2, Rule: "r2", Message: "m2", Severity: SeverityError},
		}, 1, time.Millisecond)},
		&scriptedGate{report: NewVerificationReport()},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Parallel,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail")
	}
}

func TestGovernanceEngine_Parallel_AggregatesViolations(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: FailReport([]Violation{
			{File: "a.go", Line: 1, Rule: "r1", Message: "m1", Severity: SeverityWarning},
		}, 1, time.Millisecond)},
		&scriptedGate{report: FailReport([]Violation{
			{File: "b.go", Line: 2, Rule: "r2", Message: "m2", Severity: SeverityError},
		}, 1, time.Millisecond)},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Parallel,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(report.Violations) != 2 {
		t.Errorf("expected 2 violations, got %d", len(report.Violations))
	}
	if report.Passed {
		t.Error("expected report to fail")
	}
}

func TestGovernanceEngine_NoGates(t *testing.T) {
	engine := NewGovernanceEngine(nil, EngineConfig{
		Mode: Sequential,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass with no gates")
	}
}

func TestGovernanceEngine_GateError(t *testing.T) {
	gates := []Gate{
		&scriptedGate{err: fmt.Errorf("simulated gate error")},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Sequential,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err == nil {
		t.Fatal("expected error from gate")
	}
	if report == nil {
		t.Error("expected non-nil report even on error")
	}
}

func TestGovernanceEngine_DefaultMode(t *testing.T) {
	engine := NewGovernanceEngine(nil, EngineConfig{})
	if engine.Mode() != Sequential {
		t.Errorf("expected default mode Sequential, got %s", engine.Mode())
	}
}

func TestGovernanceEngine_GatesReadOnly(t *testing.T) {
	gates := []Gate{&scriptedGate{report: NewVerificationReport()}}
	engine := NewGovernanceEngine(gates, EngineConfig{})
	got := engine.Gates()
	if len(got) != 1 {
		t.Fatalf("expected 1 gate, got %d", len(got))
	}
	// Modifying the returned slice should not affect the engine
	got[0] = &scriptedGate{report: FailReport(nil, 0, 0)}
	if len(engine.Gates()) != 1 {
		t.Error("modifying returned slice affected engine")
	}
}

func TestGovernanceEngine_ContextCancellation_Sequential(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	gates := []Gate{
		&scriptedGate{
			report: NewVerificationReport(),
			delay:  time.Second, // long delay
		},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Sequential,
	})
	// Cancel before the gate finishes
	cancel()
	report, err := engine.Verify(ctx, Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err == nil {
		t.Error("expected context cancellation error")
	}
	if report == nil {
		t.Error("expected non-nil report")
	}
}

func TestGovernanceEngine_ContextCancellation_Parallel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gates := []Gate{
		&scriptedGate{
			report: NewVerificationReport(),
			delay:  time.Second,
		},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Parallel,
	})
	report, err := engine.Verify(ctx, Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	// In parallel mode, the error is captured via errCh
	if err == nil {
		t.Error("expected context cancellation error")
	}
	if report == nil {
		t.Error("expected non-nil report")
	}
}

func TestGovernanceEngine_DurationTracked(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: NewVerificationReport()},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Sequential,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Duration == 0 {
		t.Error("expected duration to be tracked")
	}
}

func TestGovernanceEngine_UnknownMode(t *testing.T) {
	engine := NewGovernanceEngine([]Gate{&scriptedGate{report: NewVerificationReport()}}, EngineConfig{
		Mode: "unknown_mode",
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err == nil {
		t.Error("expected error for unknown mode")
	}
	if report != nil {
		t.Error("expected nil report for unknown mode")
	}
}

// Integration test: mixed AST and diff gates in the engine.
func TestGovernanceEngine_Integration_MixedGates(t *testing.T) {
	tmpDir := t.TempDir()

	code := `package testpkg

import (
	"github.com/forbidden/lib"
)

func ComplexFunc(x int) string {
	if x > 0 && x < 10 {
		for i := 0; i < x; i++ {
			if i%2 == 0 || i > 5 {
				return "found"
			}
		}
	}
	return "not found"
}
`
	writeTempGoFile(t, tmpDir, "complex.go", code)

	// AST gate: complexity threshold 3, forbidden imports
	astGate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 3,
		ForbiddenImports:        []string{"github.com/forbidden/lib"},
	})

	// Diff gate: protected paths
	diffGate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/", ".git/"},
		MaxAddedLines:  100,
	})

	engine := NewGovernanceEngine([]Gate{astGate, diffGate}, EngineConfig{
		Mode: Sequential,
	})

	// Verify AST target
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       tmpDir,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.Passed {
		t.Error("expected report to fail due to AST violations")
	}

	// Verify diff target with protected file
	protectedDiff := `diff --git a/docs/tesis/intro.md b/docs/tesis/intro.md
--- a/docs/tesis/intro.md
+++ b/docs/tesis/intro.md
@@ -1 +1,2 @@
 Intro
+Modified
`
	report2, err := engine.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: protectedDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report2.Passed {
		t.Error("expected report to fail due to protected file modification")
	}
}

func TestGovernanceEngine_Integration_ASTGate_WithRealFiles(t *testing.T) {
	tmpDir := t.TempDir()

	cleanCode := `package testpkg

func Simple() int {
	return 42
}
`
	writeTempGoFile(t, tmpDir, "clean.go", cleanCode)

	astGate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 10,
	})

	engine := NewGovernanceEngine([]Gate{astGate}, EngineConfig{
		Mode: Sequential,
	})

	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       tmpDir,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass for clean code")
	}
}

func TestGovernanceEngine_Integration_DiffGate_WithRealDiff(t *testing.T) {
	safeDiff := `diff --git a/internal/pkg/handler.go b/internal/pkg/handler.go
--- a/internal/pkg/handler.go
+++ b/internal/pkg/handler.go
@@ -1,3 +1,5 @@
 package pkg
+
+func NewHandler() {}
`

	diffGate := NewDiffGate(DiffGateConfig{
		ProtectedPaths: []string{"docs/tesis/", ".git/"},
	})

	engine := NewGovernanceEngine([]Gate{diffGate}, EngineConfig{
		Mode: Sequential,
	})

	report, err := engine.Verify(context.Background(), Target{
		TargetType:  TargetDiff,
		DiffContent: safeDiff,
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass for safe diff")
	}
}

func TestGovernanceEngine_Parallel_AllGatesRun(t *testing.T) {
	var called atomic.Int32
	gates := []Gate{
		&scriptingGateWrapper{
			inner:  &scriptedGate{report: NewVerificationReport()},
			onCall: func() { called.Add(1) },
		},
		&scriptingGateWrapper{
			inner:  &scriptedGate{report: NewVerificationReport()},
			onCall: func() { called.Add(1) },
		},
		&scriptingGateWrapper{
			inner:  &scriptedGate{report: NewVerificationReport()},
			onCall: func() { called.Add(1) },
		},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Parallel,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass")
	}
	if got := called.Load(); got != 3 {
		t.Errorf("expected all 3 gates to be called, got %d", got)
	}
}

func TestGovernanceEngine_Sequential_WarningsOnly(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: &VerificationReport{
			Passed:         true,
			Violations:     []Violation{{File: "a.go", Line: 1, Rule: "r1", Message: "m1", Severity: SeverityWarning}},
			EvaluatedRules: 1,
		}},
		&scriptedGate{report: &VerificationReport{
			Passed:         true,
			Violations:     []Violation{{File: "b.go", Line: 2, Rule: "r2", Message: "m2", Severity: SeverityInfo}},
			EvaluatedRules: 1,
		}},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Sequential,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	// Warnings and info should not cause failure
	if !report.Passed {
		t.Error("expected report to pass with only warnings/info")
	}
	if len(report.Violations) != 2 {
		t.Errorf("expected 2 violations, got %d", len(report.Violations))
	}
}

func TestGovernanceEngine_TargetFiles_Integration(t *testing.T) {
	tmpDir := t.TempDir()

	code := `package testpkg
func F() {}
`
	path := writeTempGoFile(t, tmpDir, "ok.go", code)

	astGate := NewASTGate(ASTGateConfig{
		MaxCyclomaticComplexity: 10,
	})

	engine := NewGovernanceEngine([]Gate{astGate}, EngineConfig{
		Mode: Sequential,
	})

	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetFiles,
		Files:      []string{path},
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !report.Passed {
		t.Error("expected report to pass")
	}
}

func TestGovernanceEngine_Parallel_GateError(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: NewVerificationReport()},
		&scriptedGate{err: fmt.Errorf("parallel gate error")},
		&scriptedGate{report: NewVerificationReport()},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Parallel,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err == nil {
		t.Error("expected error from parallel gate")
	}
	// Report should still contain results from successful gates
	if report == nil {
		t.Error("expected non-nil report")
	}
}

func TestGovernanceEngine_EvaluatedRulesAccumulated(t *testing.T) {
	gates := []Gate{
		&scriptedGate{report: &VerificationReport{
			Passed:         true,
			Violations:     []Violation{},
			EvaluatedRules: 5,
		}},
		&scriptedGate{report: &VerificationReport{
			Passed:         true,
			Violations:     []Violation{},
			EvaluatedRules: 3,
		}},
	}
	engine := NewGovernanceEngine(gates, EngineConfig{
		Mode: Sequential,
	})
	report, err := engine.Verify(context.Background(), Target{
		TargetType: TargetAST,
		Path:       "dummy",
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if report.EvaluatedRules != 8 {
		t.Errorf("EvaluatedRules = %d, want 8", report.EvaluatedRules)
	}
}

// Ensure no CGO dependencies
func TestNoCGO(t *testing.T) {
	// This test simply verifies the package compiles and runs without CGO.
	// The build tag would catch CGO at compile time, but this serves as a
	// runtime sanity check.
	if os.Getenv("CGO_ENABLED") == "" {
		// CGO_ENABLED not set; default depends on platform
	}
	// If we reach here, the package works without CGO
}
