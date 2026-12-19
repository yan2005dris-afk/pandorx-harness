package run_flow_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// probeProvider records every prompt it receives and returns scripted
// responses. It is the probe's model of a provider that can see what the
// engine actually sent.
type probeProvider struct {
	name     string
	mu       sync.Mutex
	prompts  []string
	pkgs     []*run_flow.ContextPackage
	resp     []run_flow.ProviderResponse
	findings [][]orchestration.Finding
	calls    int
	changed  int
}

func (p *probeProvider) Name() string { return p.name }

func (p *probeProvider) Complete(_ context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prompts = append(p.prompts, req.Prompt)
	p.pkgs = append(p.pkgs, req.ContextPackage)
	if p.calls >= len(p.resp) {
		return run_flow.ProviderResponse{Output: "EXTRA", StopReason: "no scripted response"}, nil
	}
	r := p.resp[p.calls]
	if p.calls < len(p.findings) {
		r.Findings = p.findings[p.calls]
	}
	p.calls++
	return r, nil
}

func (p *probeProvider) CountChangedLines(prev, curr string) int {
	if prev == curr {
		return 0
	}
	if p.changed > 0 {
		return p.changed
	}
	return 1
}

func (p *probeProvider) promptAt(t *testing.T, i int) string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if i >= len(p.prompts) {
		t.Fatalf("provider %s: got %d prompts, want at least %d", p.name, len(p.prompts), i+1)
	}
	return p.prompts[i]
}

const refProbeFlowYAML = `
name: ref-probe-flow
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
    prompt_template: "Implement: {{previous_output}} {{reviewer_findings}} {{previous_diff}}"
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

const (
	refProbeOrchMarker = "ORCH_CONTENT_MARKER_9f1c"
	refProbeImplMarker = "IMPL_CONTENT_MARKER_9f1c"
)

const refProbeStore = "/tmp/pandorx-probe-store/probe.db"

func refProbeSpec(t *testing.T) *orchestration.FlowSpec {
	t.Helper()
	spec, err := orchestration.ParseFlowSpec([]byte(refProbeFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	return spec
}

func refProbeFindingID(t *testing.T) string {
	t.Helper()
	id, err := orchestration.NewFindingID()
	if err != nil {
		t.Fatalf("NewFindingID: %v", err)
	}
	return id
}

// TestThePromptCarriesTheReferenceAndNotTheContent is the probe of S5: the
// prompt of a step carries directions to the output of the previous step,
// never the output itself, and the directions name the step it points at,
// the lineage that holds it, the store and the command that reads it.
func TestTheProbeRenderByReferenceCarriesDirectionsNotContent(t *testing.T) {
	spec := refProbeSpec(t)
	a := &probeProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: refProbeOrchMarker, DurationMs: 10}}}
	b := &probeProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + refProbeImplMarker, DurationMs: 10}}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	c := &probeProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	sink := newMemorySink()
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "the task", StorePath: refProbeStore,
		Providers: []run_flow.Provider{a, b, c}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	implPrompt := b.promptAt(t, 0)
	if strings.Contains(implPrompt, refProbeOrchMarker) {
		t.Errorf("the implementer prompt carries the content of the orchestrator: %s", implPrompt)
	}
	lensPrompt := c.promptAt(t, 0)
	if strings.Contains(lensPrompt, refProbeOrchMarker) || strings.Contains(lensPrompt, refProbeImplMarker) {
		t.Errorf("the lens prompt carries the content of the previous step: %s", lensPrompt)
	}

	for _, direction := range []string{"what:", "where:", "how:"} {
		if !strings.Contains(implPrompt, direction) {
			t.Errorf("the implementer prompt does not carry the %q direction: %s", direction, implPrompt)
		}
	}
	orchStep := res.Lineage.Steps[0]
	if !strings.Contains(implPrompt, orchStep.StepID) {
		t.Errorf("the implementer prompt does not name the step it points at (%s): %s", orchStep.StepID, implPrompt)
	}
	if !strings.Contains(implPrompt, res.Lineage.ID) {
		t.Errorf("the implementer prompt does not name the lineage: %s", implPrompt)
	}
	if !strings.Contains(implPrompt, refProbeStore) {
		t.Errorf("the implementer prompt does not name the store: %s", implPrompt)
	}
	wantCmd := fmt.Sprintf("pandorx lineage show %s --output %s", res.Lineage.ID, orchStep.StepID)
	if !strings.Contains(implPrompt, wantCmd) {
		t.Errorf("the implementer prompt does not carry the command %q: %s", wantCmd, implPrompt)
	}

	implStep := res.Lineage.Steps[1]
	if !strings.Contains(lensPrompt, implStep.StepID) {
		t.Errorf("the lens prompt does not name the implementer step (%s): %s", implStep.StepID, lensPrompt)
	}

	// No prompt may name a step that does not exist.
	stepRef := regexp.MustCompile(`step (s_[A-Za-z0-9]+)`)
	for _, p := range []string{implPrompt, lensPrompt, a.promptAt(t, 0)} {
		for _, m := range stepRef.FindAllStringSubmatch(p, -1) {
			found := false
			for _, s := range res.Lineage.Steps {
				if s.StepID == m[1] {
					found = true
				}
			}
			if !found {
				t.Errorf("a prompt names a step that does not exist: %q", m[1])
			}
		}
	}
}

// TestTheSealBindsTheReferenceAndNotTheContent is the probe of the seal: the
// PromptHash of the step is the hash of the reference the step received, and
// the records still verify.
func TestTheProbeRenderByReferenceSealBindsTheReference(t *testing.T) {
	spec := refProbeSpec(t)
	a := &probeProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: refProbeOrchMarker, DurationMs: 10}}}
	b := &probeProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + refProbeImplMarker, DurationMs: 10}}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	c := &probeProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	sink := newMemorySink()
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "the task", StorePath: refProbeStore,
		Providers: []run_flow.Provider{a, b, c}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	orchStep := res.Lineage.Steps[0]
	implStep := res.Lineage.Steps[1]
	if implStep.PromptHash == governance.HashString(refProbeOrchMarker) {
		t.Error("the sealed implementer attests the content of the previous step")
	}
	implPkg := b.pkgs[0]
	if implStep.PromptHash != implPkg.PromptHash {
		t.Errorf("the sealed implementer attests %s, want the manifest prompt hash %s", implStep.PromptHash, implPkg.PromptHash)
	}
	if implStep.PackageID != implPkg.PackageID {
		t.Errorf("the sealed implementer links package %q, want %q", implStep.PackageID, implPkg.PackageID)
	}
	if implStep.PackageRef != nil {
		t.Error("a sink that cannot store manifests must not yield a manifest reference")
	}
	if orchStep.PromptHash != run_flow.HashPrompt(a.promptAt(t, 0)) {
		t.Errorf("the orchestrator attests %s, want the hash of the prompt it sent", orchStep.PromptHash)
	}
	if orchStep.PromptHash == governance.HashString("the task") {
		t.Error("the orchestrator still attests the task instead of the prompt")
	}
	for _, s := range res.Lineage.StepsList() {
		if err := s.Verify(); err != nil {
			t.Errorf("Verify(%s): %v", s.StepID, err)
		}
	}
}

// TestTheFirstStepCarriesTheTaskAndNoReference is the probe of the first
// step: it has no previous step, so it carries the task and no reference.
func TestTheProbeRenderByReferenceFirstStepCarriesNoReference(t *testing.T) {
	spec := refProbeSpec(t)
	a := &probeProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: refProbeOrchMarker, DurationMs: 10}}}
	b := &probeProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + refProbeImplMarker, DurationMs: 10}}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	c := &probeProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}

	sink := newMemorySink()
	if _, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "the task", StorePath: refProbeStore,
		Providers: []run_flow.Provider{a, b, c}, Sink: sink,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	prompt := a.promptAt(t, 0)
	if !strings.Contains(prompt, "the task") {
		t.Errorf("the first step lost the task: %s", prompt)
	}
	for _, d := range []string{"what:", "where:", "how:", "pandorx lineage show"} {
		if strings.Contains(prompt, d) {
			t.Errorf("the first step carries a reference (%q): %s", d, prompt)
		}
	}
}

// TestTheCorrectionCarriesTheReferenceToTheArtifactItCorrects is the probe
// of the correction cycle: the correction runs, the changed lines are
// counted, the budget is enforced, and the prompt of the correction carries
// a reference that points at the artifact being corrected.
func TestTheProbeRenderByReferenceCorrectionCarriesTheReference(t *testing.T) {
	spec := refProbeSpec(t)
	a := &probeProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: refProbeOrchMarker, DurationMs: 10}}}
	b := &probeProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + refProbeImplMarker, DurationMs: 10},
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nCORRECTED_OUTPUT", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	c := &probeProvider{name: "c", resp: []run_flow.ProviderResponse{
		empty, empty, empty, empty,
		empty, empty, empty, empty,
	}}
	c.findings = [][]orchestration.Finding{
		{{ID: refProbeFindingID(t), Location: "x.go:1", Severity: orchestration.SeverityMajor, Claim: "missing nil check"}},
		nil, nil, nil,
		nil, nil, nil, nil,
	}
	b.changed = 7

	sink := newMemorySink()
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "the task", StorePath: refProbeStore,
		Providers: []run_flow.Provider{a, b, c}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Errorf("terminal = %q want approved", res.TerminalState)
	}
	if res.Receipt.CorrectionAttempts != 1 {
		t.Errorf("CorrectionAttempts = %d want 1", res.Receipt.CorrectionAttempts)
	}
	if res.Receipt.ChangedLines != 7 {
		t.Errorf("ChangedLines = %d want 7", res.Receipt.ChangedLines)
	}

	correctionPrompt := b.promptAt(t, 1)
	// The correction prompt carries the reviewer findings AND the previous
	// output (diff) so the Implementer can fix precisely the flagged
	// locations without regenerating everything from scratch.
	if !strings.Contains(correctionPrompt, "missing nil check") {
		t.Errorf("the correction prompt does not carry the reviewer finding: %s", correctionPrompt)
	}
	if !strings.Contains(correctionPrompt, refProbeImplMarker) {
		t.Errorf("the correction prompt does not carry the previous output diff: %s", correctionPrompt)
	}
	if prefix, _, found := strings.Cut(correctionPrompt, "missing nil check"); found && strings.Contains(prefix, refProbeImplMarker) {
		t.Errorf("previous_output carries content instead of a reference: %q", prefix)
	}
	var implStepID string
	for _, s := range res.Lineage.StepsList() {
		if s.Kind == orchestration.StepKindImplementer {
			implStepID = s.StepID
		}
	}
	if implStepID == "" {
		t.Fatal("no implementer step was sealed")
	}
	if !strings.Contains(correctionPrompt, implStepID) {
		t.Errorf("the correction reference does not point at the implementer step %q: %s", implStepID, correctionPrompt)
	}
	for _, s := range res.Lineage.StepsList() {
		if s.Kind == orchestration.StepKindCorrection {
			if want := b.pkgs[1].PromptHash; s.PromptHash != want {
				t.Errorf("the correction seal attests %s, want the manifest prompt hash %s", s.PromptHash, want)
			}
			if s.ChangedLines != 7 {
				t.Errorf("the correction counts %d changed lines, want 7", s.ChangedLines)
			}
		}
	}
}

// TestTheCorrectionBudgetIsEnforced is the probe of the bound: a correction
// that exceeds the budget escalates the lineage.
func TestTheProbeRenderByReferenceBudgetIsEnforced(t *testing.T) {
	spec := refProbeSpec(t)
	a := &probeProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: refProbeOrchMarker, DurationMs: 10}}}
	b := &probeProvider{name: "b", resp: []run_flow.ProviderResponse{
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + refProbeImplMarker, DurationMs: 10},
		{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nCORRECTED_OUTPUT", DurationMs: 10},
	}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	c := &probeProvider{name: "c", resp: []run_flow.ProviderResponse{
		empty, empty, empty, empty,
		empty, empty, empty, empty,
	}}
	c.findings = [][]orchestration.Finding{
		{{ID: refProbeFindingID(t), Location: "x.go:1", Severity: orchestration.SeverityMajor, Claim: "missing nil check"}},
		nil, nil, nil,
		{{ID: refProbeFindingID(t), Location: "x.go:2", Severity: orchestration.SeverityMajor, Claim: "still missing"}},
		nil, nil, nil,
		nil, nil, nil, nil,
	}
	b.changed = 1000

	sink := newMemorySink()
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "the task", StorePath: refProbeStore,
		Providers: []run_flow.Provider{a, b, c}, Sink: sink,
		CorrectionBudgetLines: 10,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.TerminalState != sdomain.StateEscalated {
		t.Errorf("terminal = %q want escalated (the budget is exhausted)", res.TerminalState)
	}
}
