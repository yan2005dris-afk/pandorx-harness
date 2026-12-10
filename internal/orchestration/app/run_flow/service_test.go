package run_flow_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

const scopeGateFlowYAML = `
name: scope-gate-flow
steps:
  - name: plan
    role: orchestrator
    provider_ref: planner
    prompt_template: "Plan for: {{task}}
## 7. Archivos afectados
- internal/foo/
"
  - name: code
    role: implementer
    provider_ref: code
    prompt_template: "Implement: {{previous_output}}
## Specs cubiertas
- S1 [x]

## Archivos
- internal/foo/bar.go

## Verificación
- go test ./internal/foo/... -count=1 → ok
"
  - name: review
    role: reviewer
    provider_ref: reviewer
    prompt_template: "Review {{lens}}: {{previous_output}}"
    lenses:
      - specs-contract
providers:
  - name: planner
    provider: claude
    model: opus-4
  - name: code
    provider: claude
    model: sonnet-4
  - name: reviewer
    provider: gemini
    model: gemini
`

func gitIn(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = scrubGitEnv(os.Environ())
	return cmd.CombinedOutput()
}

func scrubGitEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		key := e[:strings.IndexByte(e, '=')]
		if !strings.HasPrefix(key, "GIT_") {
			out = append(out, e)
		}
	}
	return out
}

func initScopeGateRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if _, err := gitIn(root, "git", "init"); err != nil {
		t.Skipf("git unavailable: %v", err)
	}
	if _, err := gitIn(root, "git", "config", "user.email", "test@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitIn(root, "git", "config", "user.name", "Test"); err != nil {
		t.Fatal(err)
	}
	// Unauthorized file: not under internal/foo, left uncommitted so git
	// status reports it as a touched file.
	if err := os.WriteFile(filepath.Join(root, "unauth.go"), []byte("package cmd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitIn(root, "git", "commit", "-q", "--allow-empty", "-m", "init"); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestRunFlowScopeGateFailsClosedOnUnauthorizedFile(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test needs git")
	}
	root := initScopeGateRepo(t)

	spec, err := orchestration.ParseFlowSpec([]byte(scopeGateFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{
		{Output: "# Plan\n\n## 7. Archivos afectados\n- internal/foo/\n", DurationMs: 10},
	}}
	implementer := &scriptedProvider{name: "code", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- internal/foo/bar.go\n\n## Verificación\n- go test ./internal/foo/... -count=1 → ok\n\nimplementation", DurationMs: 10},
	}}
	sink := newMemorySink()
	svc := run_flow.NewService()

	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:     spec,
		Task:         "add feature",
		Providers:    []run_flow.Provider{planner, implementer},
		Sink:         sink,
		WorkspaceDir: root,
	})
	if err == nil {
		t.Fatal("expected error for unauthorized file, got nil")
	}
	var scopeErr *run_flow.ErrScopeViolation
	if !errors.As(err, &scopeErr) {
		t.Fatalf("expected *run_flow.ErrScopeViolation, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "unauth.go") {
		t.Errorf("error should name unauthorized file, got %q", err.Error())
	}
	if res != nil && res.TerminalState != sdomain.StateInvalidated {
		t.Errorf("expected invalidated terminal state, got %v", res.TerminalState)
	}
}

func TestRunFlowDiffBudgetGateFailsClosedBeforeReview(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test needs git")
	}
	root := t.TempDir()
	if err := initGitRepoIn(root); err != nil {
		t.Fatal(err)
	}

	// Track the file under the declared dir, then grow it past 400 lines so
	// numstat reports the change and the budget gate (not the scope gate)
	// fails closed.
	bigDir := filepath.Join(root, "internal", "foo")
	if err := os.MkdirAll(bigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bigDir, "big.go"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitIn(root, "git", "add", "internal/foo/big.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitIn(root, "git", "commit", "-q", "-m", "add big.go"); err != nil {
		t.Fatal(err)
	}
	lines := make([]string, 450)
	for i := range lines {
		lines[i] = "x"
	}
	if err := os.WriteFile(filepath.Join(bigDir, "big.go"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	spec, err := orchestration.ParseFlowSpec([]byte(scopeGateFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{
		{Output: "# Plan\n\n## 7. Archivos afectados\n- internal/foo/\n", DurationMs: 10},
	}}
	implementer := &scriptedProvider{name: "code", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- internal/foo/bar.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimpl", DurationMs: 10},
	}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
	}}
	providers := []run_flow.Provider{planner, implementer, reviewer}
	sink := newMemorySink()
	svc := run_flow.NewService()

	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:     spec,
		Task:         "add feature",
		Providers:    providers,
		Sink:         sink,
		WorkspaceDir: root,
	})
	if err == nil {
		t.Fatal("expected error for over-budget diff, got nil")
	}
	var budgetErr *run_flow.ErrDiffBudgetExceeded
	if !errors.As(err, &budgetErr) {
		t.Fatalf("expected *run_flow.ErrDiffBudgetExceeded, got %T: %v", err, err)
	}
	if reviewer.CallCount() != 0 {
		t.Fatal("reviewer must not run before the diff budget gate")
	}
	if res != nil && res.TerminalState != sdomain.StateInvalidated {
		t.Errorf("expected invalidated terminal state, got %v", res.TerminalState)
	}
}

// TestRunFlowDiffBudgetGateSkipsUndeclaredWorkspace covers the case where the
// caller declares no WorkspaceDir. There is no repository the flow was scoped
// to, so the gate must not measure the process working directory (which, for
// an in-process flow, is an unrelated repository). The reviewer must run.
func TestRunFlowDiffBudgetGateSkipsUndeclaredWorkspace(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(scopeGateFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{
		{Output: "# Plan\n\n## 7. Archivos afectados\n- internal/foo/\n", DurationMs: 10},
	}}
	implementer := &scriptedProvider{name: "code", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- internal/foo/bar.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimpl", DurationMs: 10},
	}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
	}}
	sink := newMemorySink()
	svc := run_flow.NewService()

	// WorkspaceDir is deliberately empty: the gate must not fall back to the
	// process working directory.
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "add feature",
		Providers: []run_flow.Provider{planner, implementer, reviewer},
		Sink:      sink,
	})
	if err != nil {
		t.Fatalf("expected flow to proceed without a declared workspace, got: %v", err)
	}
	if reviewer.CallCount() == 0 {
		t.Error("reviewer did not run: the budget gate measured an undeclared workspace")
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Errorf("expected approved, got %v", res.TerminalState)
	}
}

func TestRunFlowAcceptsInScopeChangesAndStackedDiffs(t *testing.T) {
	tests := []struct {
		name    string
		stacked bool
	}{
		{name: "in-scope change under budget"},
		{name: "stacked strategy permits a diff over 400 lines", stacked: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if testing.Short() {
				t.Skip("integration test needs git")
			}
			root := t.TempDir()
			if err := initGitRepoIn(root); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(root, "internal", "foo"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "internal", "foo", ".keep"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := gitIn(root, "git", "add", "internal/foo/.keep"); err != nil {
				t.Fatal(err)
			}
			if _, err := gitIn(root, "git", "commit", "-q", "-m", "seed declared directory"); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(root, "internal", "foo", "change.go")
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if tc.stacked {
				if err := os.WriteFile(file, []byte("package foo\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if _, err := gitIn(root, "git", "add", "internal/foo/change.go"); err != nil {
					t.Fatal(err)
				}
				if _, err := gitIn(root, "git", "commit", "-q", "-m", "seed in-scope file"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(strings.Repeat("package foo\n", 450)), 0o644); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(file, []byte("package foo\n"), 0o644); err != nil {
				t.Fatal(err)
			}

			plan := "# Plan\n\n## 1. Descripción y alcance\nEstrategia de entrega: Un único PR a develop.\n"
			if tc.stacked {
				plan = "# Plan\n\n## 1. Descripción y alcance\nEstrategia de entrega: Stacked PRs con Work Units.\n"
			}
			plan += "\n## 2. Dependencias previas\nNone.\n\n## 7. Archivos afectados\n- internal/foo/\n"
			spec, err := orchestration.ParseFlowSpec([]byte(scopeGateFlowYAML))
			if err != nil {
				t.Fatalf("parse flow: %v", err)
			}
			planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: plan}}}
			implementer := &scriptedProvider{name: "code", resp: []run_flow.ProviderResponse{{
				Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- internal/foo/change.go\n\n## Verificación\n- go test ./... → ok\n",
			}}}
			reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "[]"}}}
			res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
				FlowSpec: spec, Task: "add feature",
				Providers: []run_flow.Provider{planner, implementer, reviewer}, Sink: newMemorySink(),
				WorkspaceDir: root,
			})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if res.TerminalState != sdomain.StateApproved || reviewer.CallCount() == 0 {
				t.Errorf("terminal=%q reviewer calls=%d, want approved after review", res.TerminalState, reviewer.CallCount())
			}
		})
	}
}

func initGitRepoIn(root string) error {
	for _, args := range [][]string{
		{"git", "init"},
		{"git", "config", "user.email", "t@example.com"},
		{"git", "config", "user.name", "T"},
		{"git", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if _, err := gitIn(root, args...); err != nil {
			return err
		}
	}
	return nil
}

func TestRunFlowMissingApplyMDSectionsSynthesizesFallback(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test needs git")
	}
	root := t.TempDir()
	if err := initGitRepoIn(root); err != nil {
		t.Fatal(err)
	}

	spec, err := orchestration.ParseFlowSpec([]byte(scopeGateFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{
		{Output: "# Plan\n\n## 7. Archivos afectados\n- internal/foo/\n", DurationMs: 10},
	}}
	// Implementer output missing required apply.md sections.
	implementer := &scriptedProvider{name: "code", resp: []run_flow.ProviderResponse{
		{Output: "just some implementation text without sections", DurationMs: 10},
	}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
		{Output: "ok", DurationMs: 10},
	}}
	providers := []run_flow.Provider{planner, implementer, reviewer}
	sink := newMemorySink()
	svc := run_flow.NewService()

	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:     spec,
		Task:         "add feature",
		Providers:    providers,
		Sink:         sink,
		WorkspaceDir: root,
	})
	if err != nil {
		t.Fatalf("expected flow to continue with synthesized fallback, got: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Errorf("expected approved, got %v", res.TerminalState)
	}
	// The fallback should be visible in the implementer step output.
	var implOut string
	for _, s := range res.Lineage.StepsList() {
		if s.Kind == orchestration.StepKindImplementer {
			implOut = s.Output
			break
		}
	}
	if implOut == "" {
		t.Fatal("expected a recorded implementer step")
	}
	if !strings.Contains(implOut, "## Harness fallback") {
		t.Errorf("expected visible harness fallback marker in step output:\n%s", implOut)
	}
	if !strings.Contains(implOut, "just some implementation text without sections") {
		t.Errorf("expected real implementer output preserved in synthesized doc:\n%s", implOut)
	}
}
