package run_flow_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

const validImplementerOutput = "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nthe code"

// variablesFlowYAML is a three-role flow whose implementer template is also
// the correction template.
func variablesFlowYAML(implementerTemplate string) string {
	return `
name: variables-flow
providers:
  - {name: a, provider: claude, model: opus-4}
  - {name: b, provider: claude, model: sonnet-4}
  - {name: c, provider: claude, model: haiku-4}
steps:
  - {name: plan, role: orchestrator, provider_ref: a, prompt_template: "Plan for: {{task}}"}
  - {name: code, role: implementer, provider_ref: b, prompt_template: ` + implementerTemplate + `}
  - name: review
    role: reviewer
    provider_ref: c
    prompt_template: "Review {{lens}}: {{previous_output}}"
    lenses: [specs-contract]
`
}

// runVariablesFlow runs the flow and returns what the implementer received.
func runVariablesFlow(t *testing.T, template string, legacy bool, impl []run_flow.ProviderResponse) (*capturingProvider, error) {
	t.Helper()
	spec, err := orchestration.ParseFlowSpec([]byte(variablesFlowYAML(template)))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	orchestrator := &capturingProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: "the plan", DurationMs: 10}}}
	implementer := &capturingProvider{name: "b", resp: impl}
	reviewer := &capturingProvider{name: "c"}
	_, err = run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task", LegacyTemplateVars: legacy,
		Providers: []run_flow.Provider{orchestrator, implementer, reviewer}, Sink: newMemorySink(),
	})
	return implementer, err
}

// TestAnUnknownPlaceholderFailsStrictly covers S8: in the target contract an
// unknown placeholder is an error, so it is never sent to a provider.
func TestAnUnknownPlaceholderFailsStrictly(t *testing.T) {
	implementer, err := runVariablesFlow(t, `"Do the work: {{not_registered}}"`, false, nil)
	if !errors.Is(err, run_flow.ErrUnknownTemplateVariable) {
		t.Fatalf("err = %v, want ErrUnknownTemplateVariable", err)
	}
	if len(implementer.prompts) != 0 {
		t.Errorf("the implementer was called with an unknown placeholder: %#v", implementer.prompts)
	}
}

// TestLegacyModeKeepsTheUnknownLiteralAndDegrades covers the opt-in window:
// the placeholder stays literal, the package records unresolved_unknown and
// is marked degraded.
func TestLegacyModeKeepsTheUnknownLiteralAndDegrades(t *testing.T) {
	implementer, err := runVariablesFlow(t, `"Do the work: {{not_registered}}"`, true,
		[]run_flow.ProviderResponse{{Output: validImplementerOutput, DurationMs: 10}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if prompt := implementer.promptAt(t, 0); !strings.Contains(prompt, "{{not_registered}}") {
		t.Errorf("the compatibility mode did not keep the literal: %s", prompt)
	}
	pkg := implementer.pkgs[0]
	if pkg == nil || !pkg.Degraded {
		t.Fatalf("package = %#v, want degraded", pkg)
	}
	var state string
	for _, variable := range pkg.Variables {
		if variable.Name == "not_registered" {
			state = variable.State
		}
	}
	if state != "unresolved_unknown" {
		t.Errorf("state = %q, want unresolved_unknown (%#v)", state, pkg.Variables)
	}
}
