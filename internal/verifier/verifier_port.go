package verifier

import (
	"context"
	"time"
)

// CheckType identifies which deterministic validation was performed.
type CheckType string

const (
	CheckCompilation CheckType = "compilation"   // tsc --noEmit
	CheckASTCoupling CheckType = "ast_coupling"  // dependency-cruiser (hexagonal layer isolation)
	CheckContract    CheckType = "contract_sync" // implements interface port check
	CheckFunctional  CheckType = "functional"    // vitest / test execution
)

// CheckResult represents the outcome of a single deterministic check.
type CheckResult struct {
	Type     CheckType     `json:"type"`
	Passed   bool          `json:"passed"`
	Command  string        `json:"command"`
	Stdout   string        `json:"stdout,omitempty"`
	Stderr   string        `json:"stderr,omitempty"`
	Duration time.Duration `json:"duration"`
	Message  string        `json:"message,omitempty"`
}

// VerificationReport bundles the complete evaluation of the sandbox.
type VerificationReport struct {
	Passed                  bool          `json:"passed"`
	ContractConformanceRate float64       `json:"contract_conformance_rate"` // CCR percentage 0.0 - 1.0
	ArchitecturalViolations int           `json:"architectural_violations"`
	TestsPassed             int           `json:"tests_passed"`
	TestsFailed             int           `json:"tests_failed"`
	Checks                  []CheckResult `json:"checks"`
	Duration                time.Duration `json:"duration"`
	WorkspaceDir            string        `json:"workspace_dir"`
}

// SandboxRunner defines the outbound port to execute commands inside an isolated environment.
type SandboxRunner interface {
	RunCommand(ctx context.Context, dir string, cmd string, args ...string) (stdout string, stderr string, exitCode int, err error)
}
