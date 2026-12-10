package verifier_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/verifier"
)

type stubRunner struct {
	outputs map[string]struct {
		stdout   string
		stderr   string
		exitCode int
	}
}

func (s *stubRunner) RunCommand(_ context.Context, _ string, cmd string, args ...string) (string, string, int, error) {
	key := cmd + " " + strings.Join(args, " ")
	if res, ok := s.outputs[key]; ok {
		return res.stdout, res.stderr, res.exitCode, nil
	}
	return "", "", 0, nil
}

func TestVerifierAllChecksPass(t *testing.T) {
	runner := &stubRunner{
		outputs: map[string]struct {
			stdout   string
			stderr   string
			exitCode int
		}{
			"npx tsc --noEmit": {exitCode: 0},
			"npx depcruise --config .dependency-cruiser.json src": {exitCode: 0},
			"npx vitest run --reporter=json":                      {exitCode: 0},
		},
	}

	svc := verifier.NewService(runner)
	report, err := svc.Verify(context.Background(), "/tmp/mock-ws")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !report.Passed {
		t.Errorf("expected report to pass, got failed")
	}
	if report.ContractConformanceRate != 1.0 {
		t.Errorf("expected CCR = 1.0, got %f", report.ContractConformanceRate)
	}
	if report.ArchitecturalViolations != 0 {
		t.Errorf("expected 0 violations, got %d", report.ArchitecturalViolations)
	}
	if len(report.Checks) != 3 {
		t.Fatalf("expected 3 checks, got %d", len(report.Checks))
	}
}

func TestVerifierFailsOnArchitecturalCoupling(t *testing.T) {
	runner := &stubRunner{
		outputs: map[string]struct {
			stdout   string
			stderr   string
			exitCode int
		}{
			"npx tsc --noEmit": {exitCode: 0},
			"npx depcruise --config .dependency-cruiser.json src": {
				stdout:   "error domain-not-to-infra: src/domain/category.entity.ts -> src/infrastructure/repo.ts",
				exitCode: 1,
			},
			"npx vitest run --reporter=json": {exitCode: 0},
		},
	}

	svc := verifier.NewService(runner)
	report, err := svc.Verify(context.Background(), "/tmp/mock-ws")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if report.Passed {
		t.Errorf("expected report to fail due to AST violation, but passed")
	}
	if report.ArchitecturalViolations != 1 {
		t.Errorf("expected 1 violation, got %d", report.ArchitecturalViolations)
	}
	// 2 out of 3 checks passed
	expectedCCR := 2.0 / 3.0
	if report.ContractConformanceRate < expectedCCR-0.01 || report.ContractConformanceRate > expectedCCR+0.01 {
		t.Errorf("expected CCR approx %f, got %f", expectedCCR, report.ContractConformanceRate)
	}
}
