package run_flow_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/refinement"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func approvalTestStore(t *testing.T) *pddsqlite.ApprovalStoreSQLite {
	t.Helper()
	db, err := platformsqlite.Open(filepath.Join(t.TempDir(), "pandorx.db"), platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return pddsqlite.NewApprovalStoreSQLite(db)
}

func planProviders() ([]run_flow.Provider, *scriptedProvider) {
	implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"}}}
	return []run_flow.Provider{
		&scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}},
		&scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan 1"}}},
		implementer,
		&scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"}}},
	}, implementer
}

func TestPlanApprovalReplaysWithoutRerunning(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(plannerFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	providers, implementer := planProviders()
	svc := run_flow.NewService().WithApprovalLedger(approvalTestStore(t))
	sink := newMemorySink()
	ctx := context.Background()

	pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: providers, Sink: sink})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	approve := run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID, PlanDecision: "approve", PlanRevision: 1,
		Providers: providers, Sink: sink, ApprovalKey: "human-key-1",
	}
	if _, err := svc.Run(ctx, approve); err != nil || implementer.CallCount() != 1 {
		t.Fatalf("approve err = %v, implementer calls = %d", err, implementer.CallCount())
	}
	replay, err := svc.Run(ctx, approve)
	if err != nil || !replay.Replayed || replay.ApprovalID == "" || implementer.CallCount() != 1 {
		t.Fatalf("replay = %#v, %v; implementer calls = %d", replay, err, implementer.CallCount())
	}

	approve.PlanDecision = "reject"
	var conflict *pdddomain.ApprovalConflictError
	if _, err := svc.Run(ctx, approve); !errors.Is(err, pdddomain.ErrApprovalConflict) || !errors.As(err, &conflict) {
		t.Fatalf("second decision error = %v, want a typed approval conflict", err)
	}
}

func TestPlanApprovalProjectsToTaskRevision(t *testing.T) {
	ctx := context.Background()
	spec, err := orchestration.ParseFlowSpec([]byte(plannerFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	workspace := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workspace, "pdd", "progress"), 0o755); err != nil {
		t.Fatal(err)
	}
	documentPath := filepath.Join(workspace, "pdd", "progress", "demo.md")
	if err := os.WriteFile(documentPath, []byte("# Plan: Demo\n\nStatus: progress\nRevision: 3\n\n## 1. Scope\n\n- S1: demo.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := platformsqlite.Open(filepath.Join(t.TempDir(), "pandorx.db"), platformsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mirror := pddsqlite.NewBoardStoreSQLite(db)
	if _, err := mirror.UpsertTask(ctx, board.Task{Slug: "demo", Title: "Demo", Status: board.TaskStatusProgress}); err != nil {
		t.Fatalf("create mirror row: %v", err)
	}
	ledger := pddsqlite.NewApprovalStoreSQLite(db)
	svc := run_flow.NewService().WithApprovalLedger(ledger).
		WithProjector(&refinement.Projector{Ledger: ledger, Mirror: mirror, WorkspaceDir: workspace})
	providers, _ := planProviders()
	sink := newMemorySink()

	pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: providers, Sink: sink})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	pending.Lineage.SQLitePlanSlug = "demo"
	approve := run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID, PlanDecision: "approve", PlanRevision: 1,
		Providers: providers, Sink: sink, ApprovalKey: "plan-projection-key",
	}
	if _, err := svc.Run(ctx, approve); err != nil {
		t.Fatalf("approve: %v", err)
	}

	content, err := os.ReadFile(documentPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "Revision: 4") || !strings.Contains(string(content), "- Proposal: plan@1") {
		t.Fatalf("living document = %q, want revision 4 with the plan approval", content)
	}
	task, err := mirror.GetTaskBySlug(ctx, "demo")
	if err != nil || task.LineageID != pending.Lineage.ID || task.ReviewVerdict != "approved" {
		t.Fatalf("mirror = %+v, %v; want the approved lineage link", task, err)
	}
	stored, err := ledger.GetByProposal(ctx, pdddomain.ProposalRef{LineageID: pending.Lineage.ID, Kind: pdddomain.ProposalKindPlan, Revision: 1})
	if err != nil || stored.State != pdddomain.ApprovalApplied || stored.TaskRevision != 4 {
		t.Fatalf("stored approval = %+v, %v; want applied at task revision 4", stored, err)
	}
}

func TestReviewApprovalReplaysWithoutRerunning(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(reviewCheckpointFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"}}}
	providers := []run_flow.Provider{
		&scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}},
		&scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"}}},
		reviewer,
	}
	svc := run_flow.NewService().WithApprovalLedger(approvalTestStore(t))
	sink := newMemorySink()
	ctx := context.Background()

	paused, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: providers, Sink: sink, RequireReviewApproval: true})
	if err != nil || paused.Lineage.EnsureReviewRevision() != 1 {
		t.Fatalf("Run err = %v, review revision = %d", err, paused.Lineage.EnsureReviewRevision())
	}
	resume := run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", Providers: providers, Sink: sink,
		LineageID: paused.Lineage.ID, ReviewDecision: "approve", RequireReviewApproval: true,
	}
	if _, err := svc.Run(ctx, resume); err != nil {
		t.Fatalf("approve: %v", err)
	}
	lensCalls := reviewer.CallCount()
	if lensCalls == 0 {
		t.Fatal("the reviewer ran no lenses after approval")
	}
	replay, err := svc.Run(ctx, resume)
	if err != nil || !replay.Replayed || reviewer.CallCount() != lensCalls {
		t.Fatalf("replay = %#v, %v; lens calls = %d, want %d", replay, err, reviewer.CallCount(), lensCalls)
	}

	resume.ReviewDecision = "reject"
	var conflict *pdddomain.ApprovalConflictError
	if _, err := svc.Run(ctx, resume); !errors.Is(err, pdddomain.ErrApprovalConflict) || !errors.As(err, &conflict) {
		t.Fatalf("second review decision error = %v, want a typed approval conflict", err)
	}
}

func TestConcurrentApprovalsApplyExactlyOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "workspace.db")
	ledgers := make([]refinement.Ledger, 0, 2)
	for i := 0; i < 2; i++ {
		db, err := platformsqlite.Open(path, platformsqlite.ScopeWorkspace)
		if err != nil {
			t.Fatalf("open connection %d: %v", i, err)
		}
		defer db.Close()
		ledgers = append(ledgers, pddsqlite.NewApprovalStoreSQLite(db))
	}
	request := pdddomain.ApprovalRequest{
		Proposal: pdddomain.ProposalRef{LineageID: "lin-race", Kind: pdddomain.ProposalKindPlan, Revision: 1},
		Decision: pdddomain.DecisionApprove,
	}
	type claimResult struct {
		outcome refinement.Outcome
		err     error
	}
	start := make(chan struct{})
	results := make(chan claimResult, len(ledgers))
	var wg sync.WaitGroup
	for _, ledger := range ledgers {
		wg.Add(1)
		go func(ledger refinement.Ledger) {
			defer wg.Done()
			<-start
			outcome, err := refinement.Claim(context.Background(), ledger, request, false)
			results <- claimResult{outcome: outcome, err: err}
		}(ledger)
	}
	close(start)
	wg.Wait()
	close(results)

	runs := 0
	for result := range results {
		switch {
		case result.err != nil:
			if !strings.Contains(result.err.Error(), "pending in another process") {
				t.Fatalf("concurrent Claim: %v", result.err)
			}
		case result.outcome.Run:
			runs++
		}
	}
	if runs != 1 {
		t.Fatalf("approvals applied = %d, want exactly 1", runs)
	}
}
