package main

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

type refRunnableProvider struct {
	name    string
	mu      sync.Mutex
	prompts []string
	out     string
}

func (p *refRunnableProvider) Name() string { return p.name }

func (p *refRunnableProvider) Complete(_ context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prompts = append(p.prompts, req.Prompt)
	return run_flow.ProviderResponse{Output: p.out, DurationMs: 1}, nil
}

func (p *refRunnableProvider) CountChangedLines(prev, curr string) int {
	if prev == curr {
		return 0
	}
	return 1
}

func (p *refRunnableProvider) promptAt(t *testing.T, i int) string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if i >= len(p.prompts) {
		t.Fatalf("provider %s: got %d prompts, want at least %d", p.name, len(p.prompts), i+1)
	}
	return p.prompts[i]
}

const refRunnableFlowYAML = `
name: ref-runnable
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
    depends_on: [plan]
    prompt_template: "Implement: {{previous_output}}"
  - name: review
    role: reviewer
    provider_ref: c
    depends_on: [code]
    prompt_template: "Review lens {{lens}}: {{previous_output}}"
    lenses:
      - specs-contract
`

func TestTheReferenceCommandReadsTheOutputItPointsAt(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "store.db")
	spec, err := orchdomain.ParseFlowSpec([]byte(refRunnableFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	a := &refRunnableProvider{name: "a", out: "THE_PLAN_OF_THE_WORK"}
	b := &refRunnableProvider{name: "b", out: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nTHE_DIFF_OF_THE_WORK"}
	c := &refRunnableProvider{name: "c", out: "[]"}
	sink, err := orchsqlite.Open(db)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "the task", StorePath: db,
		Providers: []run_flow.Provider{a, b, c}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// bbolt forbids a second open of the same file, so the store is closed
	// before the command of the reference opens it.
	if err := sink.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	implPrompt := b.promptAt(t, 0)

	orchStep := res.Lineage.Steps[0]
	for _, want := range []string{"what:", "where:", "how:"} {
		if !strings.Contains(implPrompt, want) {
			t.Errorf("the implementer prompt lacks the %q direction: %s", want, implPrompt)
		}
	}
	if !strings.Contains(implPrompt, orchStep.StepID) {
		t.Errorf("the reference does not name the step it points at (%s): %s", orchStep.StepID, implPrompt)
	}
	if !strings.Contains(implPrompt, res.Lineage.ID) {
		t.Errorf("the reference does not name the lineage: %s", implPrompt)
	}
	if !strings.Contains(implPrompt, db) {
		t.Errorf("the reference does not name the store (%s): %s", db, implPrompt)
	}
	if strings.Contains(implPrompt, "THE_PLAN_OF_THE_WORK") {
		t.Errorf("the implementer prompt carries the content of the plan: %s", implPrompt)
	}

	reHow := regexp.MustCompile(`(?m)^\s*how:\s+(pandorx lineage show .*)$`)
	m := reHow.FindStringSubmatch(implPrompt)
	if m == nil {
		t.Fatalf("no how: command in the implementer prompt: %s", implPrompt)
	}
	cmd := strings.TrimSpace(m[1])
	wantCmd := fmt.Sprintf("pandorx lineage show %s --output %s --db %s", res.Lineage.ID, orchStep.StepID, db)
	if cmd != wantCmd {
		t.Errorf("the command is %q, want %q", cmd, wantCmd)
	}

	out, err := executeCapability(t, "lineage", "show", res.Lineage.ID, "--output", orchStep.StepID, "--db", db)
	if err != nil {
		t.Fatalf("the command of the reference failed: %v", err)
	}
	if strings.TrimSpace(out) != "THE_PLAN_OF_THE_WORK" {
		t.Errorf("the command printed %q, want the output of the step it points at", out)
	}
}
