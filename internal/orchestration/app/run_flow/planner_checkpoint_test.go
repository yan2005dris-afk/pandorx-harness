package run_flow_test

import (
	"context"
	"path/filepath"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

const plannerFlowYAML = `
name: pdd-flow
providers:
  - name: coordinator
    provider: claude
    model: opus
  - name: planner
    provider: claude
    model: sonnet
  - name: implementer
    provider: opencode
    model: gpt
  - name: reviewer
    provider: gemini
    model: gemini
steps:
  - name: coordinate
    role: orchestrator
    provider_ref: coordinator
    prompt_template: "Coordinate: {{task}}"
  - name: plan
    role: planner
    provider_ref: planner
    prompt_template: "Plan: {{previous_output}} {{plan_feedback}}"
  - name: implement
    role: implementer
    provider_ref: implementer
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: reviewer
    prompt_template: "Review {{lens}}: {{previous_output}}"
    lenses: [specs-contract, reuse-cohesion, complexity-clarity, security-resilience]
`

func TestPlannerCheckpointRequiresCurrentExplicitApproval(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(plannerFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	orchestrator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan revision 1"}}}
	implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"}}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{
		{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"},
	}}
	providers := []run_flow.Provider{orchestrator, planner, implementer, reviewer}
	sink := newMemorySink()
	svc := run_flow.NewService()
	ctx := context.Background()

	pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: providers, Sink: sink})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !pending.AwaitingPlanApproval || pending.TerminalState != sdomain.StateAwaitingPlanApproval || pending.PlanRevision != 1 {
		t.Fatalf("pending = %#v", pending)
	}
	if implementer.CallCount() != 0 {
		t.Fatalf("implementer ran before approval: %d calls", implementer.CallCount())
	}

	stale, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID, PlanDecision: "approve", PlanRevision: 2,
		Providers: providers, Sink: sink,
	})
	if err == nil || stale != nil {
		t.Fatalf("stale approval result = %#v, err = %v", stale, err)
	}
	if implementer.CallCount() != 0 {
		t.Fatalf("implementer ran after stale approval: %d calls", implementer.CallCount())
	}

	completed, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID, PlanDecision: "approve", PlanRevision: 1,
		Providers: providers, Sink: sink,
	})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if completed.TerminalState != sdomain.StateApproved || implementer.CallCount() != 1 {
		t.Fatalf("completed state=%q implementer calls=%d", completed.TerminalState, implementer.CallCount())
	}

	// Idempotency / Replay guard: an approved plan cannot be re-approved.
	replay, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID, PlanDecision: "approve", PlanRevision: 1,
		Providers: providers, Sink: sink,
	})
	if err == nil || replay != nil {
		t.Fatalf("replay approval must fail, got result=%#v, err=%v", replay, err)
	}
	if implementer.CallCount() != 1 {
		t.Fatalf("implementer must not re-run on replay approval: %d calls", implementer.CallCount())
	}
}

func TestPlannerChangesCreateNewPendingRevisionAndRejectSkipsImplementation(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(plannerFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	newProviders := func() ([]run_flow.Provider, *scriptedProvider, *scriptedProvider) {
		orchestrator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}}
		planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{
			{Output: "plan 1", SessionID: "planner-sess-1"},
			{Output: "plan 2", SessionID: "planner-sess-1", SessionResumed: true},
		}}
		implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"}}}
		reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"}}}
		return []run_flow.Provider{orchestrator, planner, implementer, reviewer}, planner, implementer
	}
	ctx := context.Background()
	t.Run("request changes persists a new revision that must be approved", func(t *testing.T) {
		providers, planner, implementer := newProviders()
		sink, svc := newMemorySink(), run_flow.NewService()
		pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: providers, Sink: sink})
		if err != nil {
			t.Fatal(err)
		}
		revised, err := svc.Run(ctx, run_flow.RunFlowRequest{
			FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID, PlanDecision: "request_changes", PlanRevision: 1,
			PlanFeedback: "include rollback considerations", Providers: providers, Sink: sink,
		})
		if err != nil {
			t.Fatalf("request changes: %v", err)
		}
		if !revised.AwaitingPlanApproval || revised.PlanRevision != 2 || planner.CallCount() != 2 || implementer.CallCount() != 0 {
			t.Fatalf("revised=%#v planner calls=%d implementer calls=%d", revised, planner.CallCount(), implementer.CallCount())
		}
		if got := revised.Lineage.PlanRevisions[0].Decision; got != "request_changes" {
			t.Fatalf("revision 1 decision = %q", got)
		}
		if revised.Lineage.PlanRevisions[0].ProviderSessionID != "planner-sess-1" {
			t.Fatalf("revision 1 session = %q, want planner-sess-1", revised.Lineage.PlanRevisions[0].ProviderSessionID)
		}
		if len(planner.requests) != 2 {
			t.Fatalf("planner requests count = %d, want 2", len(planner.requests))
		}
		if planner.requests[0].SessionID != "" {
			t.Fatalf("turn 1 session = %q, want empty", planner.requests[0].SessionID)
		}
		if planner.requests[1].SessionID != "planner-sess-1" {
			t.Fatalf("turn 2 session = %q, want planner-sess-1", planner.requests[1].SessionID)
		}
	})

	t.Run("reject invalidates without implementation", func(t *testing.T) {
		providers, _, implementer := newProviders()
		sink, svc := newMemorySink(), run_flow.NewService()
		pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: providers, Sink: sink})
		if err != nil {
			t.Fatal(err)
		}
		result, err := svc.Run(ctx, run_flow.RunFlowRequest{
			FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID, PlanDecision: "reject", PlanRevision: 1,
			Providers: providers, Sink: sink,
		})
		if err != nil {
			t.Fatalf("reject: %v", err)
		}
		if result.TerminalState != sdomain.StateInvalidated || implementer.CallCount() != 0 {
			t.Fatalf("state=%q implementer calls=%d", result.TerminalState, implementer.CallCount())
		}
	})
}

func TestPlannerCheckpointSurvivesBoltReopen(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(plannerFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	orchestrator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}}
	planner := &scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "durable plan"}}}
	implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"}}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"}}}
	providers := []run_flow.Provider{orchestrator, planner, implementer, reviewer}
	dbPath := filepath.Join(t.TempDir(), "lineage.db")
	sink, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	pending, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "durable feature", Providers: providers, Sink: sink,
	})
	if err != nil {
		t.Fatalf("start PDD flow: %v", err)
	}
	if err := sink.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	sink, err = orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer sink.Close()
	completed, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "durable feature", LineageID: pending.Lineage.ID,
		PlanDecision: "approve", PlanRevision: 1, Providers: providers, Sink: sink,
	})
	if err != nil {
		t.Fatalf("resume approved plan: %v", err)
	}
	if completed.TerminalState != sdomain.StateApproved || implementer.CallCount() != 1 {
		t.Fatalf("state=%q implementer calls=%d", completed.TerminalState, implementer.CallCount())
	}
}
