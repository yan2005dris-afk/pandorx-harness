package run_flow_test

import (
	"context"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

const reviewCheckpointFlowYAML = `
name: review-checkpoint-flow
providers:
  - name: coordinator
    provider: claude
    model: opus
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

func TestRunFlowPausesAtReviewApprovalCheckpoint(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(reviewCheckpointFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	coordinator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}}
	implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"},
	}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{
		{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"},
	}}
	providers := []run_flow.Provider{coordinator, implementer, reviewer}
	sink := newMemorySink()
	svc := run_flow.NewService()
	ctx := context.Background()

	res, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec:              spec,
		Task:                  "feature",
		Providers:             providers,
		Sink:                  sink,
		RequireReviewApproval: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if !res.AwaitingReviewApproval {
		t.Fatalf("expected AwaitingReviewApproval=true, got false")
	}
	if res.TerminalState != sdomain.StateAwaitingReviewApproval {
		t.Fatalf("expected TerminalState=%s, got %s", sdomain.StateAwaitingReviewApproval, res.TerminalState)
	}
	if reviewer.CallCount() != 0 {
		t.Fatalf("expected 0 reviewer calls before approval, got %d", reviewer.CallCount())
	}
}

func TestRunFlowResumesFromReviewApprovalCheckpoint(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(reviewCheckpointFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}

	coordinator := &scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}}
	implementer := &scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"},
	}}
	reviewer := &scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{
		{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"},
	}}
	providers := []run_flow.Provider{coordinator, implementer, reviewer}
	sink := newMemorySink()
	svc := run_flow.NewService()
	ctx := context.Background()

	res, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec:              spec,
		Task:                  "feature",
		Providers:             providers,
		Sink:                  sink,
		RequireReviewApproval: true,
	})
	if err != nil {
		t.Fatalf("Run step 1: %v", err)
	}

	// Resume with approval
	res2, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec:              spec,
		Task:                  "feature",
		Providers:             providers,
		Sink:                  sink,
		LineageID:             res.Lineage.ID,
		ReviewDecision:        "approve",
		RequireReviewApproval: true,
	})
	if err != nil {
		t.Fatalf("Run resume: %v", err)
	}

	if res2.AwaitingReviewApproval {
		t.Fatalf("expected completed flow, got AwaitingReviewApproval=true")
	}
	if res2.TerminalState != sdomain.StateApproved {
		t.Fatalf("expected TerminalState=%s, got %s", sdomain.StateApproved, res2.TerminalState)
	}
	if reviewer.CallCount() == 0 {
		t.Fatalf("expected reviewer calls after approval, got 0")
	}
}
