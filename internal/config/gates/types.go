package gates

import (
	"context"
	"time"
)

// GateType identifies the kind of verification gate.
type GateType string

const (
	GateASTComplexity    GateType = "ast_complexity"
	GateForbiddenImports GateType = "forbidden_imports"
	GateDiffBoundary     GateType = "diff_boundary"
	GateFileProtection   GateType = "file_protection"
)

// Severity indicates how critical a violation is.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
	SeverityInfo    Severity = "info"
)

// Violation records a single policy breach detected by a gate.
type Violation struct {
	File     string   `json:"file"`
	Line     int      `json:"line"`
	Rule     string   `json:"rule"`
	Message  string   `json:"message"`
	Severity Severity `json:"severity"`
}

// VerificationReport is the deterministic output of one or more gates.
type VerificationReport struct {
	Passed         bool          `json:"passed"`
	Violations     []Violation   `json:"violations"`
	EvaluatedRules int           `json:"evaluated_rules"`
	Duration       time.Duration `json:"duration"`
}

// Target describes what artifact a gate should verify.
type Target struct {
	TargetType  TargetType `json:"target_type"`
	Path        string     `json:"path"`
	Files       []string   `json:"files"`
	DiffContent string     `json:"diff_content,omitempty"`
}

// TargetType identifies the kind of target artifact.
type TargetType string

const (
	TargetAST   TargetType = "ast"
	TargetDiff  TargetType = "diff"
	TargetFiles TargetType = "files"
)

// Gate is the interface every verification gate must implement.
type Gate interface {
	Verify(ctx context.Context, target Target) (*VerificationReport, error)
}

// HasError reports whether the report contains at least one error-severity violation.
func (r *VerificationReport) HasError() bool {
	if r == nil {
		return false
	}
	for _, v := range r.Violations {
		if v.Severity == SeverityError {
			return true
		}
	}
	return false
}

// Merge combines another report into this one, accumulating violations and
// keeping the worst outcome. The final Passed status is determined solely by
// whether any SeverityError violation exists — warnings and info do not flip
// the verdict.
func (r *VerificationReport) Merge(other *VerificationReport) {
	if r == nil {
		return
	}
	if other == nil {
		return
	}
	r.Violations = append(r.Violations, other.Violations...)
	r.EvaluatedRules += other.EvaluatedRules
	if other.Duration > r.Duration {
		r.Duration = other.Duration
	}
	// Deterministic: only SeverityError makes the report fail
	r.Passed = !r.HasError()
}

// NewVerificationReport creates a passed report with zero violations.
func NewVerificationReport() *VerificationReport {
	return &VerificationReport{
		Passed:     true,
		Violations: []Violation{},
	}
}

// FailReport creates a failed report with the given violations.
func FailReport(violations []Violation, evaluatedRules int, duration time.Duration) *VerificationReport {
	return &VerificationReport{
		Passed:         false,
		Violations:     violations,
		EvaluatedRules: evaluatedRules,
		Duration:       duration,
	}
}
