package verifier

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// VerifierService coordinates the execution of deterministic verification checks
// against synthesized backend code inside an isolated sandbox.
type VerifierService struct {
	runner SandboxRunner
}

// NewVerifierService wires the verifier application service with its sandbox runner.
func NewVerifierService(runner SandboxRunner) *VerifierService {
	return &VerifierService{runner: runner}
}

// Verify executes the 4-phase deterministic pipeline:
// 1. TypeScript syntax & type compilation (tsc --noEmit)
// 2. AST architectural layer dependency check (dependency-cruiser)
// 3. Automated functional tests (vitest / npm test)
func (s *VerifierService) Verify(ctx context.Context, workspaceDir string) (*VerificationReport, error) {
	if workspaceDir == "" {
		return nil, fmt.Errorf("verifier service: workspaceDir is required")
	}

	start := time.Now()
	report := &VerificationReport{
		WorkspaceDir: workspaceDir,
		Passed:       true,
		Checks:       []CheckResult{},
	}

	// Phase 1: TypeScript compilation check
	compCheck := s.runCheck(ctx, workspaceDir, CheckCompilation, "npx", "tsc", "--noEmit")
	report.Checks = append(report.Checks, compCheck)
	if !compCheck.Passed {
		report.Passed = false
	}

	// Phase 2: AST architectural coupling check (Hexagonal boundaries)
	// Rules forbid domain -> infrastructure or domain -> application imports
	astCheck := s.runCheck(ctx, workspaceDir, CheckASTCoupling, "npx", "depcruise", "--config", ".dependency-cruiser.json", "src")
	if !astCheck.Passed {
		report.Passed = false
		report.ArchitecturalViolations = countViolations(astCheck.Stdout + "\n" + astCheck.Stderr)
	}
	report.Checks = append(report.Checks, astCheck)

	// Phase 3: Functional unit and integration tests
	testCheck := s.runCheck(ctx, workspaceDir, CheckFunctional, "npx", "vitest", "run", "--reporter=json")
	if !testCheck.Passed {
		report.Passed = false
	}
	report.Checks = append(report.Checks, testCheck)

	// Calculate Contract Conformance Rate (CCR)
	// Base metrics: compilation + clean architecture + functional validation
	totalWeight := 3.0
	passedWeight := 0.0
	if compCheck.Passed {
		passedWeight += 1.0
	}
	if astCheck.Passed {
		passedWeight += 1.0
	}
	if testCheck.Passed {
		passedWeight += 1.0
	}
	report.ContractConformanceRate = passedWeight / totalWeight
	report.Duration = time.Since(start)

	return report, nil
}

func (s *VerifierService) runCheck(ctx context.Context, dir string, checkType CheckType, cmd string, args ...string) CheckResult {
	start := time.Now()
	stdout, stderr, exitCode, err := s.runner.RunCommand(ctx, dir, cmd, args...)
	duration := time.Since(start)

	passed := exitCode == 0 && err == nil

	return CheckResult{
		Type:     checkType,
		Passed:   passed,
		Command:  cmd + " " + strings.Join(args, " "),
		Stdout:   stdout,
		Stderr:   stderr,
		Duration: duration,
	}
}

func countViolations(output string) int {
	// Simple heuristic count of dependency-cruiser error lines
	lines := strings.Split(output, "\n")
	count := 0
	for _, l := range lines {
		if strings.Contains(strings.ToLower(l), "error") && strings.Contains(l, "->") {
			count++
		}
	}
	if count == 0 {
		return 1 // At least 1 violation if command failed
	}
	return count
}
