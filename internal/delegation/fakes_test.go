package delegation_test

// Shared fakes copied from the runner external test package: the delegation
// tests live in their own module package and cannot see runner's test-only
// helpers.

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

type scriptedProvider struct {
	name             string
	mu               sync.Mutex
	resp             []runner.ProviderResponse
	findings         [][]orchestration.Finding // optional per-call findings
	calls            int
	changedLinesHint int // used when CountChangedLines is called with empty prev/curr
	requests         []runner.ProviderRequest
	readsWorkspace   *bool
	capabilities     *runner.ProviderCapabilitySet
}

func (p *scriptedProvider) ProviderCapabilities() runner.ProviderCapabilitySet {
	if p.capabilities != nil {
		return *p.capabilities
	}
	return runner.ProviderCapabilitySet{SessionContinuity: true}
}

func (p *scriptedProvider) ReadsWorkspace() bool {
	if p.readsWorkspace != nil {
		return *p.readsWorkspace
	}
	return true
}

func (p *scriptedProvider) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func (p *scriptedProvider) Name() string { return p.name }

func (p *scriptedProvider) Complete(_ context.Context, req runner.ProviderRequest) (runner.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	if p.calls >= len(p.resp) {
		return runner.ProviderResponse{Output: "", StopReason: "no scripted response"}, nil
	}
	r := p.resp[p.calls]
	if p.calls < len(p.findings) {
		r.Findings = p.findings[p.calls]
	}
	p.calls++
	return r, nil
}

func (p *scriptedProvider) CountChangedLines(prev, curr string) int {
	if prev == "" {
		return p.changedLinesHint
	}
	if curr == "" {
		return 0
	}
	if prev == curr {
		return 0
	}
	if p.changedLinesHint > 0 {
		return p.changedLinesHint
	}
	// Default: count lines that differ. Use a simple line-set heuristic
	// that is good enough for tests: count the absolute difference in
	// newline counts, floor 1 if there is any change at all.
	pc := strings.Count(prev, "\n")
	cc := strings.Count(curr, "\n")
	diff := pc - cc
	if diff < 0 {
		diff = -diff
	}
	if diff == 0 {
		return 1
	}
	return diff
}

type memorySink struct {
	mu       sync.Mutex
	lineages map[string]*orchestration.Lineage
}

func newMemorySink() *memorySink {
	return &memorySink{lineages: map[string]*orchestration.Lineage{}}
}

func (m *memorySink) Save(_ context.Context, l *orchestration.Lineage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lineages[l.ID] = l
	return nil
}

func (m *memorySink) Load(_ context.Context, id string) (*orchestration.Lineage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.lineages[id]
	if !ok {
		return nil, nil
	}
	return l, nil
}

const flowYAML = `
name: t-flow
providers:
  - name: a
    provider: claude
    model: opus-4
  - name: b
    provider: claude
    model: sonnet-4
  - name: c
    provider: claude
    model: haiku-4
steps:
  - name: plan
    role: orchestrator
    provider_ref: a
    prompt_template: "Plan for: {{task}}"
  - name: code
    role: implementer
    provider_ref: b
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: c
    prompt_template: "Review lens {{lens}}: {{previous_output}}"
    lenses:
      - specs-contract
      - reuse-cohesion
      - complexity-clarity
      - security-resilience
`

type delegatedMaterializer struct {
	mu    sync.Mutex
	paths []string
}

func (m *delegatedMaterializer) Materialize(stepID, content string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	path := fmt.Sprintf("/tmp/%s.md", stepID)
	m.paths = append(m.paths, path)
	return path, nil
}

func (m *delegatedMaterializer) written() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.paths))
	copy(out, m.paths)
	return out
}

// delegatedRole builds a role of a delegated run.
func delegatedRole(id, ref, provider, model string) runner.DelegatedRole {
	return runner.DelegatedRole{
		Profile: capabilities.AgentProfile{ID: id, Version: "1.0.0", Provider: provider, Model: model},
		Ref:     ref,
	}
}

func delegatedRequest(worker, reviewer *scriptedProvider, sink runner.LineageSink, m runner.OutputMaterializer) runner.DelegatedRunRequest {
	return runner.DelegatedRunRequest{
		Task:                     "add a /ping endpoint",
		LineageName:              "delegate:implementer",
		Worker:                   delegatedRole("implementer", "worker", "mock", "a-model"),
		Reviewer:                 delegatedRole("reviewer", "reviewer", "mock", "a-model"),
		Lenses:                   orchestration.NativeLenses(),
		WorkPrompt:               "Do the work.",
		ReviewPromptTemplate:     "Review the work at {{work}}.",
		CorrectionPromptTemplate: "Fix the work at {{work}}: {{reviewer_feedback}}",
		WorkerProvider:           worker,
		ReviewerProvider:         reviewer,
		Sink:                     sink,
		Materializer:             m,
	}
}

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
