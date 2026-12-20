package gates

import (
	"testing"
	"time"
)

func TestSeverityConstants(t *testing.T) {
	tests := []struct {
		name     string
		severity Severity
		want     string
	}{
		{"error", SeverityError, "error"},
		{"warning", SeverityWarning, "warning"},
		{"info", SeverityInfo, "info"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if string(tt.severity) != tt.want {
				t.Errorf("Severity = %q, want %q", tt.severity, tt.want)
			}
		})
	}
}

func TestGateTypeConstants(t *testing.T) {
	tests := []struct {
		name string
		gt   GateType
		want string
	}{
		{"ast_complexity", GateASTComplexity, "ast_complexity"},
		{"forbidden_imports", GateForbiddenImports, "forbidden_imports"},
		{"diff_boundary", GateDiffBoundary, "diff_boundary"},
		{"file_protection", GateFileProtection, "file_protection"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if string(tt.gt) != tt.want {
				t.Errorf("GateType = %q, want %q", tt.gt, tt.want)
			}
		})
	}
}

func TestTargetTypeConstants(t *testing.T) {
	tests := []struct {
		name string
		tt   TargetType
		want string
	}{
		{"ast", TargetAST, "ast"},
		{"diff", TargetDiff, "diff"},
		{"files", TargetFiles, "files"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if string(tt.tt) != tt.want {
				t.Errorf("TargetType = %q, want %q", tt.tt, tt.want)
			}
		})
	}
}

func TestVerificationReport_HasError(t *testing.T) {
	tests := []struct {
		name     string
		report   *VerificationReport
		wantBool bool
	}{
		{
			name:     "nil report",
			report:   nil,
			wantBool: false,
		},
		{
			name: "no violations",
			report: &VerificationReport{
				Passed:     true,
				Violations: []Violation{},
			},
			wantBool: false,
		},
		{
			name: "only warnings",
			report: &VerificationReport{
				Passed: true,
				Violations: []Violation{
					{File: "a.go", Line: 1, Rule: "r1", Message: "m1", Severity: SeverityWarning},
					{File: "b.go", Line: 2, Rule: "r2", Message: "m2", Severity: SeverityInfo},
				},
			},
			wantBool: false,
		},
		{
			name: "one error",
			report: &VerificationReport{
				Passed: false,
				Violations: []Violation{
					{File: "c.go", Line: 3, Rule: "r3", Message: "m3", Severity: SeverityError},
				},
			},
			wantBool: true,
		},
		{
			name: "error mixed with warnings",
			report: &VerificationReport{
				Passed: false,
				Violations: []Violation{
					{File: "a.go", Line: 1, Rule: "r1", Message: "m1", Severity: SeverityWarning},
					{File: "b.go", Line: 2, Rule: "r2", Message: "m2", Severity: SeverityError},
				},
			},
			wantBool: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.report.HasError()
			if got != tt.wantBool {
				t.Errorf("HasError() = %v, want %v", got, tt.wantBool)
			}
		})
	}
}

func TestVerificationReport_Merge(t *testing.T) {
	t.Run("merge two passed reports", func(t *testing.T) {
		a := NewVerificationReport()
		a.EvaluatedRules = 3
		a.Duration = time.Second
		a.Violations = []Violation{
			{File: "a.go", Line: 1, Rule: "r1", Message: "m1", Severity: SeverityInfo},
		}

		b := NewVerificationReport()
		b.EvaluatedRules = 2
		b.Duration = 2 * time.Second
		b.Violations = []Violation{
			{File: "b.go", Line: 2, Rule: "r2", Message: "m2", Severity: SeverityWarning},
		}

		a.Merge(b)

		if !a.Passed {
			t.Error("expected merged report to pass")
		}
		if a.EvaluatedRules != 5 {
			t.Errorf("EvaluatedRules = %d, want 5", a.EvaluatedRules)
		}
		if len(a.Violations) != 2 {
			t.Errorf("Violations len = %d, want 2", len(a.Violations))
		}
		if a.Duration != 2*time.Second {
			t.Errorf("Duration = %v, want 2s", a.Duration)
		}
	})

	t.Run("merge with error makes it fail", func(t *testing.T) {
		a := NewVerificationReport()
		b := FailReport([]Violation{
			{File: "c.go", Line: 3, Rule: "r3", Message: "m3", Severity: SeverityError},
		}, 1, time.Millisecond)

		a.Merge(b)

		if a.Passed {
			t.Error("expected merged report to fail")
		}
		if !a.HasError() {
			t.Error("expected merged report to have error")
		}
	})

	t.Run("merge nil other is no-op", func(t *testing.T) {
		a := NewVerificationReport()
		a.EvaluatedRules = 5
		a.Merge(nil)
		if a.EvaluatedRules != 5 {
			t.Errorf("EvaluatedRules changed after merging nil: %d", a.EvaluatedRules)
		}
		if !a.Passed {
			t.Error("expected passed to remain true")
		}
	})

	t.Run("merge nil receiver is safe", func(t *testing.T) {
		var a *VerificationReport
		b := NewVerificationReport()
		a.Merge(b) // should not panic
	})
}

func TestNewVerificationReport(t *testing.T) {
	r := NewVerificationReport()
	if r == nil {
		t.Fatal("NewVerificationReport returned nil")
	}
	if !r.Passed {
		t.Error("expected new report to pass")
	}
	if r.Violations == nil {
		t.Error("expected violations to be empty slice, not nil")
	}
	if len(r.Violations) != 0 {
		t.Errorf("expected zero violations, got %d", len(r.Violations))
	}
}

func TestFailReport(t *testing.T) {
	violations := []Violation{
		{File: "x.go", Line: 10, Rule: "forbidden-import", Message: "import not allowed", Severity: SeverityError},
	}
	r := FailReport(violations, 3, 100*time.Millisecond)

	if r == nil {
		t.Fatal("FailReport returned nil")
	}
	if r.Passed {
		t.Error("expected failed report")
	}
	if len(r.Violations) != 1 {
		t.Errorf("violations len = %d, want 1", len(r.Violations))
	}
	if r.EvaluatedRules != 3 {
		t.Errorf("EvaluatedRules = %d, want 3", r.EvaluatedRules)
	}
	if r.Duration != 100*time.Millisecond {
		t.Errorf("Duration = %v, want 100ms", r.Duration)
	}
}

func TestViolation_Fields(t *testing.T) {
	v := Violation{
		File:     "internal/pkg/handler.go",
		Line:     42,
		Rule:     "cyclomatic-complexity",
		Message:  "function complexity 15 exceeds threshold 10",
		Severity: SeverityWarning,
	}
	if v.File != "internal/pkg/handler.go" {
		t.Errorf("File = %q", v.File)
	}
	if v.Line != 42 {
		t.Errorf("Line = %d", v.Line)
	}
	if v.Rule != "cyclomatic-complexity" {
		t.Errorf("Rule = %q", v.Rule)
	}
	if v.Message != "function complexity 15 exceeds threshold 10" {
		t.Errorf("Message = %q", v.Message)
	}
	if v.Severity != SeverityWarning {
		t.Errorf("Severity = %q", v.Severity)
	}
}

func TestTarget_Fields(t *testing.T) {
	target := Target{
		TargetType:  TargetAST,
		Path:        "internal/pkg/",
		Files:       []string{"a.go", "b.go"},
		DiffContent: "",
	}
	if target.TargetType != TargetAST {
		t.Errorf("TargetType = %q", target.TargetType)
	}
	if target.Path != "internal/pkg/" {
		t.Errorf("Path = %q", target.Path)
	}
	if len(target.Files) != 2 {
		t.Errorf("Files len = %d", len(target.Files))
	}
}
