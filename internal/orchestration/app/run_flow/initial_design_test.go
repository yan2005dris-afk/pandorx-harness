package run_flow_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

type designWritingProvider struct {
	*scriptedProvider
	path string
}

func (p *designWritingProvider) Complete(ctx context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	path := filepath.Join(req.WorkspaceDir, p.path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return run_flow.ProviderResponse{}, err
	}
	if err := os.WriteFile(path, []byte("# Design"), 0o600); err != nil {
		return run_flow.ProviderResponse{}, err
	}
	if p.path == "main.go" {
		for _, args := range [][]string{{"add", p.path}, {"commit", "-qm", "out of scope"}} {
			if out, err := gitIn(req.WorkspaceDir, append([]string{"git"}, args...)...); err != nil {
				return run_flow.ProviderResponse{}, fmt.Errorf("git %v: %w: %s", args, err, out)
			}
		}
	}
	return p.scriptedProvider.Complete(ctx, req)
}

func TestRunFlowInitialDesignRequiresApprovalAndEnforcesScope(t *testing.T) {
	for _, tc := range []struct {
		name, path string
		allowed    bool
	}{
		{"Markdown only", "docs/plan/services.md", true},
		{"Production code rejected", "main.go", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("PANDORX_WORKTREE_DIR", t.TempDir())
			if err := initTestGitRepo(t, root); err != nil {
				t.Fatal(err)
			}
			spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
			if err != nil {
				t.Fatal(err)
			}
			design := &designWritingProvider{&scriptedProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "design for approval"}}}, tc.path}
			implementer, reviewer := &scriptedProvider{name: "b"}, &scriptedProvider{name: "c"}
			req := run_flow.RunFlowRequest{
				WorkspaceDir: root, FlowSpec: spec, Task: "Quiero construir un proyecto nuevo",
				Providers: []run_flow.Provider{design, implementer, reviewer}, Sink: newMemorySink(),
			}
			service := run_flow.NewService()
			out, err := service.Run(t.Context(), req)
			if !tc.allowed {
				if err == nil || !strings.Contains(err.Error(), "main.go") {
					t.Fatalf("expected scope violation: %+v, %v", out, err)
				}
				return
			}
			if err != nil || !out.AwaitingPlanApproval || out.PlanningReason == "" {
				t.Fatalf("design should pause for approval: %+v, %v", out, err)
			}
			if out.Lineage.ReviewWorktree == root || out.Lineage.DesignHeadSHA == "" {
				t.Fatal("expected an isolated design checkpoint")
			}
			req.LineageID, req.PlanDecision, req.PlanRevision = out.Lineage.ID, "approve", out.PlanRevision
			approved, err := service.Run(t.Context(), req)
			if err != nil || approved.TerminalState != sdomain.StateApproved || implementer.CallCount()+reviewer.CallCount() != 0 {
				t.Fatalf("design approval must close without applying: %+v, %v", approved, err)
			}
		})
	}
}
