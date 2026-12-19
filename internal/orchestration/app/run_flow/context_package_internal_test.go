package run_flow

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

const (
	fixtureTask   = "TASK_MARKER_fixture"
	fixtureMemory = "MEMORY_MARKER_fixture"
)

// fixtureLineage is a pinned flow with one recorded memory recall: the
// provenance the package must reference without copying.
func fixtureLineage(t *testing.T) *orchestration.Lineage {
	t.Helper()
	spec := orchestration.FlowSpec{Schema: orchestration.FlowSchemaV1, Version: "1.0.0", Name: "fixture-flow"}
	lineage := orchestration.NewLineage("lin_fixture", spec.Name, "fixture task")
	if _, err := lineage.PinFlow(spec); err != nil {
		t.Fatalf("pin flow: %v", err)
	}
	lineage.RecordMemoryRecall([]orchestration.MemoryRecall{{ID: "mem_fixture_1", Score: 0.9}, {ID: "mem_fixture_2", Score: 0.5}})
	return lineage
}

// fixtureParts covers every block channel with fake sources: a memory block,
// the step template, a verification section, a replayed turn and a session.
func fixtureParts(lineage *orchestration.Lineage) promptParts {
	parts := promptParts{}
	parts.add("memory", fixtureMemory, memorySource(lineage))
	parts.add("step_template", "Implement "+fixtureTask, stepTemplateSource(lineage, "code"))
	parts.add("verification_evidence", "Run the tests.", localSource("VerificationEvidenceInstructions"))
	parts = append(parts,
		promptPart{kind: "history", channel: BlockChannelMessages, text: "earlier turn", source: BlockSource{
			Owner: "chat", Ref: "turn:msg_fixture_1", TurnID: "msg_fixture_1", TurnRole: "user", TurnSeq: 1, TurnHash: contentHash("earlier turn"),
		}},
		promptPart{kind: "provider_session", channel: BlockChannelSession, text: "sess_fixture", source: BlockSource{
			Owner: "provider", Ref: "provider_session", Origin: "provider-session:sess_fixture",
		}},
	)
	return parts
}

func fixtureVars() map[string]string {
	return map[string]string{"task": fixtureTask, "retrieved_context": fixtureMemory}
}

func fixtureWindow(maxTokens int) ContextWindow {
	return RunFlowRequest{ModelContextWindows: map[string]int{"sonnet-4": maxTokens}}.contextWindowFor("sonnet-4")
}

func fixturePackage(t *testing.T, lineage *orchestration.Lineage, parts promptParts, vars map[string]string) *ContextPackage {
	t.Helper()
	ref := orchestration.ProviderRef{Name: "a", Provider: "claude", Model: "sonnet-4"}
	pkg, _, err := freezePackage(lineage, &ref, "implementer", "step_fixture_1", "", parts, vars, nil, fixtureWindow(200000))
	if err != nil {
		t.Fatalf("freeze package: %v", err)
	}
	return pkg
}

func freezeFixture(t *testing.T, parts promptParts, window ContextWindow) (*ContextPackage, error) {
	t.Helper()
	ref := orchestration.ProviderRef{Name: "a", Provider: "claude", Model: "sonnet-4"}
	pkg, _, err := freezePackage(fixtureLineage(t), &ref, "implementer", "step_fixture_1", "", parts, fixtureVars(), nil, window)
	return pkg, err
}

func TestContextPackageGolden(t *testing.T) {
	lineage := fixtureLineage(t)
	parts := fixtureParts(lineage)
	pkg := fixturePackage(t, lineage, parts, fixtureVars())

	prompt, err := os.ReadFile("testdata/context-package/implementer.prompt.golden")
	if err != nil {
		t.Fatalf("read prompt golden: %v", err)
	}
	if got := parts.join(); got != string(prompt) {
		t.Fatalf("prompt bytes changed:\n got: %q\nwant: %q", got, prompt)
	}
	manifest, err := json.Marshal(pkg)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	golden, err := os.ReadFile("testdata/context-package/implementer.manifest.golden.json")
	if err != nil {
		t.Fatalf("read manifest golden: %v", err)
	}
	if string(manifest) != string(golden) {
		t.Fatalf("manifest bytes changed:\n got: %s\nwant: %s", manifest, golden)
	}
	if strings.Contains(string(manifest), fixtureTask) || strings.Contains(string(manifest), fixtureMemory) {
		t.Fatalf("manifest carries source content, not just references")
	}
}

func TestContextPackageRetryKeepsIdentity(t *testing.T) {
	lineage := fixtureLineage(t)
	first := fixturePackage(t, lineage, fixtureParts(lineage), fixtureVars())
	retry := fixturePackage(t, lineage, fixtureParts(lineage), fixtureVars())
	if first.PackageID != retry.PackageID || first.PromptHash != retry.PromptHash {
		t.Fatalf("same inputs changed the package: %s/%s vs %s/%s", first.PackageID, first.PromptHash, retry.PackageID, retry.PromptHash)
	}

	changed := fixtureVars()
	changed["task"] = "TASK_MARKER_changed"
	if other := fixturePackage(t, lineage, fixtureParts(lineage), changed); other.PackageID == first.PackageID {
		t.Fatalf("a changed variable kept package_id %s", first.PackageID)
	}
	changedParts := fixtureParts(lineage)
	changedParts[1].text += " with more instructions"
	if other := fixturePackage(t, lineage, changedParts, fixtureVars()); other.PromptHash == first.PromptHash {
		t.Fatalf("a changed prompt kept prompt_hash %s", first.PromptHash)
	}
}

func TestContextPackageValidation(t *testing.T) {
	lineage := fixtureLineage(t)
	base := fixturePackage(t, lineage, fixtureParts(lineage), fixtureVars())
	prompt := fixtureParts(lineage).join()
	cases := []struct {
		name   string
		mutate func(*ContextPackage) string
	}{
		{"unknown schema", func(p *ContextPackage) string { p.Schema = "pandorx.context_package/v2"; return prompt }},
		{"tampered prompt", func(p *ContextPackage) string { return prompt + " tampered" }},
		{"non-canonical id", func(p *ContextPackage) string { p.PackageID = contentHash("other"); return prompt }},
		{"duplicate block", func(p *ContextPackage) string { p.Blocks = append(p.Blocks, p.Blocks[0]); return prompt }},
		{"unknown counted_in", func(p *ContextPackage) string { p.Variables[0].CountedIn = "b99"; return prompt }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(base)
			if err != nil {
				t.Fatalf("marshal base: %v", err)
			}
			var tampered ContextPackage
			if err := json.Unmarshal(raw, &tampered); err != nil {
				t.Fatalf("unmarshal base: %v", err)
			}
			if err := tampered.Validate(tc.mutate(&tampered)); err == nil {
				t.Fatalf("Validate accepted %s", tc.name)
			}
		})
	}
}

func TestContextPackageAppliesTheWindowBudget(t *testing.T) {
	pkg, err := freezeFixture(t, fixtureParts(fixtureLineage(t)), fixtureWindow(24))
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if len(pkg.Totals.Dropped) == 0 || pkg.Totals.EstimatedTokens > *pkg.Window.PackageBudget {
		t.Fatalf("budget not applied: %+v", pkg.Totals)
	}
	for _, block := range pkg.Blocks {
		if block.Kind == "memory" {
			t.Fatalf("memory was not dropped first")
		}
	}
}

func TestContextPackageOverBudgetIsTyped(t *testing.T) {
	_, err := freezeFixture(t, fixtureParts(fixtureLineage(t)), fixtureWindow(8))
	var over *ContextPackageOverBudgetError
	if !errors.Is(err, ErrContextPackageOverBudget) || !errors.As(err, &over) || over.Excess <= 0 || len(over.Blocks) == 0 {
		t.Fatalf("want typed error, got %v", err)
	}
}

func TestContextPackageRecordsProducerBudgetAndTruncation(t *testing.T) {
	lineage := fixtureLineage(t)
	parts := fixtureParts(lineage)
	parts[0].budgets = []ContextBudgetUsage{{ID: BudgetMemoryTotal, Limit: 1000, Used: 6}}
	parts[0].truncation = &BlockTruncation{Policy: "section_boundary", Marker: "[...]", DroppedTokens: 12}
	pkg := fixturePackage(t, lineage, parts, fixtureVars())
	if got := pkg.Blocks[0]; got.Budgets[0].Remaining != 994 || got.Truncation.DroppedTokens != 12 {
		t.Fatalf("block = %+v", got)
	}
	if len(pkg.BudgetPlan) != 4 || pkg.BudgetPlan[3].ID != BudgetPackageTotal {
		t.Fatalf("budget plan = %+v", pkg.BudgetPlan)
	}
}
