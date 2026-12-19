package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// TestTheFlowGivesEachRoleItsOwnModel proves that one provider can run a
// different model per role.
//
// The person may have a single provider —Antigravity, which carries its own
// session and asks for no API key— and still want Argon for the orchestrator
// and Flash for the implementer. Each role carries its own id, and the
// runtime is the same for all of them.
func TestTheFlowGivesEachRoleItsOwnModel(t *testing.T) {
	roles := []struct{ role, model string }{
		{"orchestrator", "gemini-4-argon-high"},
		{"planner", "gemini-4-argon-medium"},
		{"implementer", "gemini-3.8-flash-medium"},
		{"reviewer", "claude-opus-5-5-low"},
	}
	providers := map[string]string{}
	for _, item := range roles {
		providers[item.role] = "antigravity"
	}

	spec := pddFlowSpec(roles, providers)
	if err := spec.Validate(); err != nil {
		t.Fatalf("the spec is not valid: %v", err)
	}
	if len(spec.Providers) != len(roles) {
		t.Fatalf("the spec holds %d providers, want %d", len(spec.Providers), len(roles))
	}
	for _, ref := range spec.Providers {
		want := ""
		for _, item := range roles {
			if item.role == ref.Name {
				want = item.model
			}
		}
		if want == "" {
			t.Errorf("the spec holds a provider %q that is not a role", ref.Name)
			continue
		}
		if ref.Model != want {
			t.Errorf("the role %q runs %q, want %q", ref.Name, ref.Model, want)
		}
		if ref.Provider != "antigravity" {
			t.Errorf("the role %q runs on %q, want antigravity", ref.Name, ref.Provider)
		}
	}
}

// pddFlowGoldenHash is the canonical hash of the shipped PDD flow for the
// canonical role configuration below. A mismatch means a step, prompt, lens or
// budget changed: a published version is immutable, so copy the flow under a
// new pddFlowVersion instead of editing this one, update this constant and say
// in the commit what changed (ADR 0043 D2).
const pddFlowGoldenHash = "sha256:2e7f9f6d33acc26eefe2d5d96e86a8d3a1723c229f390620c9100b96bc98d275"

// TestPDDFlowSpecDeclaresAVersionedIdentity pins that the built-in PDD flow is
// a published template: explicit identity and a reproducible hash for the same
// role configuration.
func TestPDDFlowSpecDeclaresAVersionedIdentity(t *testing.T) {
	roles := []struct{ role, model string }{
		{"orchestrator", "gemini-4-argon-high"},
		{"planner", "gemini-4-argon-medium"},
		{"implementer", "gemini-3.8-flash-medium"},
		{"reviewer", "claude-opus-5-5-low"},
	}
	providers := map[string]string{
		"orchestrator": "antigravity", "planner": "antigravity",
		"implementer": "antigravity", "reviewer": "antigravity",
	}

	spec := pddFlowSpec(roles, providers)
	if err := spec.Validate(); err != nil {
		t.Fatalf("the PDD flow is not valid: %v", err)
	}
	want := orchdomain.FlowIdentity{Schema: orchdomain.FlowSchemaV1, Name: "pdd", Version: pddFlowVersion}
	if got := spec.Identity(); got != want {
		t.Fatalf("identity = %#v, want %#v", got, want)
	}
	first, err := spec.CanonicalHash()
	if err != nil {
		t.Fatal(err)
	}
	second, err := pddFlowSpec(roles, providers).CanonicalHash()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("the same PDD flow hashed differently: %s != %s", first, second)
	}
	if first != pddFlowGoldenHash {
		t.Fatalf("the PDD flow changed: golden %s, now %s; publish a new pddFlowVersion (copy and edit) and update pddFlowGoldenHash with the reason", pddFlowGoldenHash, first)
	}
}

func TestPDDFlowSpecIncludesProjectProfileInPlannerPrompt(t *testing.T) {
	roles := []struct{ role, model string }{
		{"orchestrator", "gemini-4-argon-high"},
		{"planner", "gemini-4-argon-medium"},
		{"implementer", "gemini-3.8-flash-medium"},
		{"reviewer", "claude-opus-5-5-low"},
	}
	providers := map[string]string{
		"orchestrator": "antigravity",
		"planner":      "antigravity",
		"implementer":  "antigravity",
		"reviewer":     "antigravity",
	}

	spec := pddFlowSpec(roles, providers)
	var planStep *struct {
		found  bool
		prompt string
	}
	for _, step := range spec.Steps {
		if step.Name == "plan" {
			planStep = &struct {
				found  bool
				prompt string
			}{found: true, prompt: step.PromptTemplate}
			break
		}
	}
	if planStep == nil || !planStep.found {
		t.Fatal("step 'plan' not found in pddFlowSpec")
	}
	want := "Project context: {{project_profile}}"
	if !strings.Contains(planStep.prompt, want) {
		t.Fatalf("planner prompt template does not contain %q:\n%s", want, planStep.prompt)
	}
}

// savePendingLineage stores an awaiting-plan lineage bound to a conversation
// and a task, the way the flow leaves it before the human decides.
func savePendingLineage(t *testing.T, dbPath, id, chatSessionID, taskSlug string) {
	t.Helper()
	sink, err := orchsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer sink.Close()
	lineage := orchdomain.NewLineage(id, "pdd", "REQ-"+id+": pending request")
	lineage.ChatSessionID = chatSessionID
	lineage.SQLitePlanSlug = taskSlug
	lineage.State = sdomain.StateAwaitingPlanApproval
	lineage.PlanRevisions = []orchdomain.PlanRevision{{Revision: 1, StepID: "step-" + id, OutputHash: "hash-" + id}}
	if err := sink.Save(context.Background(), lineage); err != nil {
		t.Fatalf("save lineage %s: %v", id, err)
	}
}

// TestPendingCheckpointIsScopedToItsConversation proves that a pending plan is
// recovered by the conversation (or task) that produced it and not by being
// the latest one of the workspace.
func TestPendingCheckpointIsScopedToItsConversation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	savePendingLineage(t, dbPath, "lin-a", "conv-a", "")
	savePendingLineage(t, dbPath, "lin-b", "conv-b", "task-b")
	savePendingLineage(t, dbPath, "lin-unbound", "", "")
	runner := setupFlowRunner{dbPath: dbPath}
	ctx := context.Background()

	got, err := runner.PendingCheckpoint(ctx, tui.PendingScope{ChatSessionID: "conv-a"})
	if err != nil || got == nil || got.LineageID != "lin-a" {
		t.Fatalf("conversation a recovered %#v, err %v; want lin-a", got, err)
	}
	got, err = runner.PendingCheckpoint(ctx, tui.PendingScope{ChatSessionID: "conv-b"})
	if err != nil || got == nil || got.LineageID != "lin-b" {
		t.Fatalf("conversation b recovered %#v, err %v; want lin-b", got, err)
	}
	got, err = runner.PendingCheckpoint(ctx, tui.PendingScope{TaskSlug: "task-b"})
	if err != nil || got == nil || got.LineageID != "lin-b" {
		t.Fatalf("task b recovered %#v, err %v; want lin-b", got, err)
	}
	got, err = runner.PendingCheckpoint(ctx, tui.PendingScope{ChatSessionID: "conv-c"})
	if err != nil || got != nil {
		t.Fatalf("an unrelated conversation recovered %#v, err %v; want nothing", got, err)
	}
}

// TestPendingCheckpointRefusesTwoProposalsForOneConversation pins that the
// pending lookup fails explicitly instead of deciding which of two plans the
// person meant.
func TestPendingCheckpointRefusesTwoProposalsForOneConversation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pandorx.db")
	savePendingLineage(t, dbPath, "lin-1", "conv-a", "")
	savePendingLineage(t, dbPath, "lin-2", "conv-a", "")
	runner := setupFlowRunner{dbPath: dbPath}

	got, err := runner.PendingCheckpoint(context.Background(), tui.PendingScope{ChatSessionID: "conv-a"})
	if err == nil {
		t.Fatalf("two pending proposals returned %#v, want an explicit error", got)
	}
	for _, id := range []string{"lin-1", "lin-2"} {
		if !strings.Contains(err.Error(), id) {
			t.Errorf("the error does not name %s: %v", id, err)
		}
	}
}
