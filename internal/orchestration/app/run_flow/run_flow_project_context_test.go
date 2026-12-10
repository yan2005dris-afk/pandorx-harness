package run_flow_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// recordingProvider keeps the prompt it received.
type recordingProvider struct {
	name    string
	mu      sync.Mutex
	prompts []string
}

func (p *recordingProvider) Name() string { return p.name }

func (p *recordingProvider) Complete(_ context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prompts = append(p.prompts, req.Prompt)
	return run_flow.ProviderResponse{Output: "the plan", DurationMs: 10}, nil
}

func (p *recordingProvider) CountChangedLines(_, _ string) int { return 0 }

func (p *recordingProvider) firstPrompt() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.prompts) == 0 {
		return ""
	}
	return p.prompts[0]
}

// stubProjectContext returns a fixed project context.
type stubProjectContext struct {
	text string
	err  error
}

func (s stubProjectContext) ProjectContext(_ context.Context) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return s.text, nil
}

func TestTheOrchestratorReceivesTheProjectProfile(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	provider := &recordingProvider{name: "a"}
	svc := run_flow.NewService().WithProjectContext(stubProjectContext{
		text: "# Project profile\n\n- Answer: Full-stack application",
	})

	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:          spec,
		Task:              "task",
		Providers:         []run_flow.Provider{provider},
		Sink:              newMemorySink(),
		DirectFulfillment: true,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	prompt := provider.firstPrompt()
	if !strings.Contains(prompt, "# Project profile") {
		t.Fatalf("the orchestrator did not receive the profile:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Full-stack application") {
		t.Fatalf("the profile did not reach the prompt:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Plan for: task") {
		t.Fatalf("the original prompt is missing:\n%s", prompt)
	}
}

func TestAFlowWithoutAProjectProfileStillReceivesRoleGuidance(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	provider := &recordingProvider{name: "a"}
	svc := run_flow.NewService()

	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:          spec,
		Task:              "task",
		Providers:         []run_flow.Provider{provider},
		Sink:              newMemorySink(),
		DirectFulfillment: true,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if prompt := provider.firstPrompt(); !strings.HasPrefix(prompt, "Plan for: task\n\n## Criterio técnico del orquestador") {
		t.Fatalf("prompt = %q, want the flow template followed by role guidance", prompt)
	}
}

func TestAProfileThatCannotBeReadDoesNotStopTheFlow(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	provider := &recordingProvider{name: "a"}
	svc := run_flow.NewService().WithProjectContext(stubProjectContext{err: errors.New("the database is gone")})

	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:          spec,
		Task:              "task",
		Providers:         []run_flow.Provider{provider},
		Sink:              newMemorySink(),
		DirectFulfillment: true,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if prompt := provider.firstPrompt(); !strings.HasPrefix(prompt, "Plan for: task\n\n## Criterio técnico del orquestador") {
		t.Fatalf("prompt = %q, want the flow template followed by role guidance", prompt)
	}
}

func TestThePlannerReceivesTheProjectProfile(t *testing.T) {
	const plannerFlowWithContextYAML = `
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
    prompt_template: "Coordinate: {{task}}\nProject context: {{project_profile}}"
  - name: plan
    role: planner
    provider_ref: planner
    prompt_template: "Plan: {{previous_output}}\nProject context: {{project_profile}}\n{{plan_feedback}}"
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
	spec, err := orchestration.ParseFlowSpec([]byte(plannerFlowWithContextYAML))
	if err != nil {
		t.Fatal(err)
	}
	orchestrator := &recordingProvider{name: "coordinator"}
	planner := &recordingProvider{name: "planner"}
	implementer := &recordingProvider{name: "implementer"}
	reviewer := &recordingProvider{name: "reviewer"}
	providers := []run_flow.Provider{orchestrator, planner, implementer, reviewer}

	svc := run_flow.NewService().WithProjectContext(stubProjectContext{
		text: "# Project profile\n\n- Answer: Full-stack application",
	})

	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec:  spec,
		Task:      "feature",
		Providers: providers,
		Sink:      newMemorySink(),
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	plannerPrompt := planner.firstPrompt()
	if !strings.Contains(plannerPrompt, "# Project profile") {
		t.Fatalf("the planner did not receive the profile:\n%s", plannerPrompt)
	}
	if !strings.Contains(plannerPrompt, "Full-stack application") {
		t.Fatalf("the profile did not reach the planner prompt:\n%s", plannerPrompt)
	}
}
