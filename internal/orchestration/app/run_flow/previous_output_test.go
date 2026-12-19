package run_flow_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// capturingProvider records the prompts it receives.
type capturingProvider struct {
	name    string
	mu      sync.Mutex
	prompts []string
	pkgs    []*run_flow.ContextPackage
	resp    []run_flow.ProviderResponse
}

func (p *capturingProvider) Name() string { return p.name }

func (p *capturingProvider) Complete(_ context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prompts = append(p.prompts, req.Prompt)
	p.pkgs = append(p.pkgs, req.ContextPackage)
	if len(p.resp) == 0 {
		return run_flow.ProviderResponse{Output: "ok"}, nil
	}
	out := p.resp[0]
	p.resp = p.resp[1:]
	return out, nil
}

func (p *capturingProvider) CountChangedLines(string, string) int { return 0 }

func (p *capturingProvider) promptAt(t *testing.T, index int) string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if index >= len(p.prompts) {
		t.Fatalf("the provider received %d prompts, want at least %d", len(p.prompts), index+1)
	}
	return p.prompts[index]
}

// TestThePromptCarriesTheReferenceAndNotTheContent covers S5: the prompt of a
// step carries directions to the output of the previous step, never the
// output itself.
func TestThePromptCarriesTheReferenceAndNotTheContent(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	orchestrator := &capturingProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan of the work, in full", DurationMs: 10},
	}}
	implementer := &capturingProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code", DurationMs: 10},
	}}
	lens := &capturingProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task", StorePath: ".pandorx/pandorx.db",
		Providers: []run_flow.Provider{orchestrator, implementer, lens}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	prompt := implementer.promptAt(t, 0)
	if strings.Contains(prompt, "the plan of the work, in full") {
		t.Errorf("the prompt carries the content of the previous step: %s", prompt)
	}

	// The reference carries what to read, where it is, and how to get there.
	for _, direction := range []string{"what:", "where:", "how:"} {
		if !strings.Contains(prompt, direction) {
			t.Errorf("the prompt does not carry the %q direction: %s", direction, prompt)
		}
	}
	parentStepID := res.Lineage.Steps[0].StepID
	if !strings.Contains(prompt, parentStepID) {
		t.Errorf("the prompt does not name the step it points at (%s): %s", parentStepID, prompt)
	}
	if !strings.Contains(prompt, res.Lineage.ID) {
		t.Errorf("the prompt does not name the lineage that holds it: %s", prompt)
	}
	if !strings.Contains(prompt, ".pandorx/pandorx.db") {
		t.Errorf("the prompt does not name the store: %s", prompt)
	}
	if !strings.Contains(prompt, "pandorx lineage show") {
		t.Errorf("the prompt does not say how to read it: %s", prompt)
	}

	// The lens reads the same artifact without the implementer passing it.
	lensPrompt := lens.promptAt(t, 0)
	if strings.Contains(lensPrompt, "the code") {
		t.Errorf("the lens prompt carries the content of the previous step: %s", lensPrompt)
	}
	if !strings.Contains(lensPrompt, "what:") {
		t.Errorf("the lens prompt does not carry the reference: %s", lensPrompt)
	}
}

// TestTheSealedStepBindsTheReferenceAndNotTheContent covers the seal: a step
// attests what it received, and what it received is the reference.
func TestTheSealedStepBindsTheReferenceAndNotTheContent(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	orchestrator := &capturingProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan of the work, in full", DurationMs: 10},
	}}
	implementer := &capturingProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code", DurationMs: 10},
	}}
	lens := &capturingProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	res, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task", StorePath: ".pandorx/pandorx.db",
		Providers: []run_flow.Provider{orchestrator, implementer, lens}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	implementerStep := res.Lineage.Steps[1]
	if implementerStep.PromptHash == governance.HashString("the plan of the work, in full") {
		t.Error("the sealed step attests the content of the previous step")
	}
	if implementerStep.PromptHash == "" {
		t.Error("the sealed step attests nothing")
	}
}

// TestThePromptOfTheFirstStepCarriesNoReference covers the orchestrator: it
// has no previous step, so there is nothing to point at.
func TestThePromptOfTheFirstStepCarriesNoReference(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	orchestrator := &capturingProvider{name: "a", resp: []run_flow.ProviderResponse{
		{Output: "the plan", DurationMs: 10},
	}}
	implementer := &capturingProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code", DurationMs: 10},
	}}
	lens := &capturingProvider{name: "c", resp: []run_flow.ProviderResponse{
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
		{Output: "lens output", DurationMs: 10},
	}}

	sink := newMemorySink()
	svc := run_flow.NewService()
	if _, err := svc.Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task",
		Providers: []run_flow.Provider{orchestrator, implementer, lens}, Sink: sink,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	prompt := orchestrator.promptAt(t, 0)
	if strings.Contains(prompt, "what:") {
		t.Errorf("the first step points at a previous step that does not exist: %s", prompt)
	}
	if !strings.Contains(prompt, "task") {
		t.Errorf("the first step lost the task: %s", prompt)
	}
}
