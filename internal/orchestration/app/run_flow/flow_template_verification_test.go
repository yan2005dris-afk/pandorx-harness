package run_flow_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// The governed PDD flow has a plan checkpoint and five review lenses, so it
// exercises the mandatory approval and the full review with a pinned template.
const flowFixtureDir = "testdata/flows"

const governedImplementation = "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"

// goldenTemplate is one entry of the golden manifest: the published identity
// and hash of a fixture plus the note that explains what the version is.
type goldenTemplate struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Hash    string `json:"hash"`
	Note    string `json:"note"`
}

func loadGoldenManifest(t *testing.T) []goldenTemplate {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(flowFixtureDir, "manifest.golden.json"))
	if err != nil {
		t.Fatalf("read golden manifest: %v", err)
	}
	var manifest []goldenTemplate
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse golden manifest: %v", err)
	}
	if len(manifest) == 0 {
		t.Fatal("the golden manifest is empty: a version without identity is not verifiable")
	}
	return manifest
}

func loadFlowFixture(t *testing.T, name, version string) *orchestration.FlowSpec {
	t.Helper()
	path := filepath.Join(flowFixtureDir, fmt.Sprintf("%s-v%s.yaml", name, version))
	spec, err := orchestration.LoadFlowSpec(path)
	if err != nil {
		t.Fatalf("load flow fixture %s: %v", path, err)
	}
	return spec
}

func mustPin(t *testing.T, spec *orchestration.FlowSpec) orchestration.FlowPin {
	t.Helper()
	pin, err := spec.Pin()
	if err != nil {
		t.Fatalf("pin %s: %v", spec.Identity(), err)
	}
	return pin
}

// governedProviders returns one fresh cast for a run of the governed fixture:
// orchestration, plan, implementation and one response per review lens.
func governedProviders() []run_flow.Provider {
	reviewResponses := make([]run_flow.ProviderResponse, len(orchestration.NativeLenses()))
	for i := range reviewResponses {
		reviewResponses[i] = run_flow.ProviderResponse{Output: "ok"}
	}
	return []run_flow.Provider{
		&scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}},
		&scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan revision 1"}}},
		&scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: governedImplementation}}},
		&scriptedProvider{name: "reviewer", resp: reviewResponses},
	}
}

// TestGovernedFlowGoldenManifest is the golden manifest of the versioned
// fixtures (ADR 0043 D2). A published version is immutable: a mismatch means
// the fixture was edited in place, and the failure explains how to publish a
// new version instead.
func TestGovernedFlowGoldenManifest(t *testing.T) {
	manifest := loadGoldenManifest(t)
	listed := map[string]goldenTemplate{}
	identities := map[orchestration.FlowIdentity]goldenTemplate{}
	hashes := map[string]orchestration.FlowIdentity{}
	for _, entry := range manifest {
		if entry.Note == "" {
			t.Errorf("manifest entry %s@%s has no note: say what the version is", entry.Name, entry.Version)
		}
		spec := loadFlowFixture(t, entry.Name, entry.Version)
		id := spec.Identity()
		if previous, duplicate := identities[id]; duplicate {
			t.Errorf("identity %s is listed twice: %s and %s", id, previous.Hash, entry.Hash)
		}
		identities[id] = entry
		if previous, duplicate := hashes[entry.Hash]; duplicate {
			t.Errorf("%s and %s share the hash %s: a new version must change the content", previous, id, entry.Hash)
		}
		hashes[entry.Hash] = id
		listed[fmt.Sprintf("%s-v%s.yaml", entry.Name, entry.Version)] = entry

		if got := mustPin(t, spec).Hash; got != entry.Hash {
			t.Fatalf(`template %s changed: the manifest has %s (%q) but the fixture now hashes %s.
Do not edit a published version in place: copy %s-v%s.yaml to the next version, edit the copy,
bump its version and add a manifest entry whose note says what changed (ADR 0043 D2).`,
				id, entry.Hash, entry.Note, got, entry.Name, entry.Version)
		}
	}

	files, err := filepath.Glob(filepath.Join(flowFixtureDir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if _, ok := listed[filepath.Base(file)]; !ok {
			t.Errorf("fixture %s is not in the golden manifest: every version must have an identity",
				filepath.Base(file))
		}
	}
}

// TestGovernedFlowV2IsACopyOfV1 pins the copy-and-edit rule: v2 is exactly v1
// with a new version and the declared review-prompt change. If v1 were edited
// in place to produce v2, this comparison and the golden manifest both fail.
func TestGovernedFlowV2IsACopyOfV1(t *testing.T) {
	v1 := loadFlowFixture(t, "pdd-governed", "1")
	v2 := loadFlowFixture(t, "pdd-governed", "2")
	if v1.Identity().Name != v2.Identity().Name || v1.Identity().Version == v2.Identity().Version {
		t.Fatalf("v1 %s and v2 %s must be two versions of one template", v1.Identity(), v2.Identity())
	}

	copied := *v1
	copied.Version = "2"
	copied.Steps = append([]orchestration.StepSpec(nil), v1.Steps...)
	for i := range copied.Steps {
		if copied.Steps[i].Name == "review" {
			for _, step := range v2.Steps {
				if step.Name == "review" {
					copied.Steps[i].PromptTemplate = step.PromptTemplate
				}
			}
		}
	}
	if err := copied.Validate(); err != nil {
		t.Fatalf("the copied template is not valid: %v", err)
	}
	if !reflect.DeepEqual(copied, *v2) {
		t.Fatal("v2 is not v1 plus a version bump and the review-prompt change: a published version was edited in place")
	}
}

// TestPinnedInstanceNeverSwitchesVersion covers the compatibility contract:
// publishing v2 does not move an instance pinned to v1, and resuming it with
// v2 is a clear typed error that names both identities, never a silent switch.
func TestPinnedInstanceNeverSwitchesVersion(t *testing.T) {
	ctx := context.Background()
	v1 := loadFlowFixture(t, "pdd-governed", "1")
	v2 := loadFlowFixture(t, "pdd-governed", "2")
	pin1, pin2 := mustPin(t, v1), mustPin(t, v2)
	svc := run_flow.NewService()
	sink := newMemorySink()

	pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: v1, Task: "feature", Providers: governedProviders(), Sink: sink})
	if err != nil {
		t.Fatalf("Run v1: %v", err)
	}
	if !pending.AwaitingPlanApproval {
		t.Fatalf("v1 did not pause at the plan checkpoint: %#v", pending)
	}
	if pin, ok := pending.Lineage.PinnedTemplate(); !ok || pin != pin1 {
		t.Fatalf("v1 instance pinned %#v ok=%v, want %#v", pin, ok, pin1)
	}

	// v2 is now the published fixture; the v1 instance still resumes on v1.
	completed, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: v1, Task: "feature", LineageID: pending.Lineage.ID,
		PlanDecision: "approve", PlanRevision: 1, Providers: governedProviders(), Sink: sink,
	})
	if err != nil {
		t.Fatalf("resume the v1 instance while v2 is published: %v", err)
	}
	if completed.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal state = %q, want approved", completed.TerminalState)
	}
	if pin, _ := completed.Lineage.PinnedTemplate(); pin != pin1 {
		t.Fatalf("the pin moved across the resume: %#v", pin)
	}

	// A second v1 instance refuses v2 before running anything.
	second, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: v1, Task: "feature", Providers: governedProviders(), Sink: sink})
	if err != nil {
		t.Fatalf("Run second v1 instance: %v", err)
	}
	driftProviders := governedProviders()
	_, err = svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: v2, Task: "feature", LineageID: second.Lineage.ID,
		PlanDecision: "approve", PlanRevision: 1, Providers: driftProviders, Sink: sink,
	})
	var drift *orchestration.FlowDriftError
	if !errors.As(err, &drift) {
		t.Fatalf("expected a typed drift error resuming v1 with v2, got %v", err)
	}
	if drift.Pinned != pin1 || drift.Current != pin2 {
		t.Fatalf("drift = %#v, want pinned %#v and current %#v", drift, pin1, pin2)
	}
	for _, want := range []string{"pdd-governed@1", "pdd-governed@2", pin1.Hash, pin2.Hash, "restore the pinned template"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the drift error does not name %q: %v", want, err)
		}
	}
	for _, provider := range driftProviders {
		if calls := provider.(*scriptedProvider).CallCount(); calls != 0 {
			t.Errorf("provider %s ran %d times under drift", provider.Name(), calls)
		}
	}

	// The pinned template is still available, so the instance is not lost.
	if _, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: v1, Task: "feature", LineageID: second.Lineage.ID,
		PlanDecision: "approve", PlanRevision: 1, Providers: governedProviders(), Sink: sink,
	}); err != nil {
		t.Fatalf("resume the v1 instance after the rejected v2: %v", err)
	}
}

// TestPinnedVersionKeepsMandatoryPlanApproval pins ADR 0043 D6 with A35:
// versioning never skips the human checkpoint, the same approval replays from
// the ledger without re-running work, and a new version needs its own approval.
func TestPinnedVersionKeepsMandatoryPlanApproval(t *testing.T) {
	ctx := context.Background()
	v1 := loadFlowFixture(t, "pdd-governed", "1")
	v2 := loadFlowFixture(t, "pdd-governed", "2")
	pin1 := mustPin(t, v1)
	svc := run_flow.NewService().WithApprovalLedger(approvalTestStore(t))
	sink := newMemorySink()

	providers := governedProviders()
	implementer := providers[2].(*scriptedProvider)
	pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: v1, Task: "feature", Providers: providers, Sink: sink})
	if err != nil {
		t.Fatalf("Run v1: %v", err)
	}
	if !pending.AwaitingPlanApproval || implementer.CallCount() != 0 {
		t.Fatalf("the plan checkpoint did not pause: awaiting=%v implementer calls=%d",
			pending.AwaitingPlanApproval, implementer.CallCount())
	}

	approve := run_flow.RunFlowRequest{
		FlowSpec: v1, Task: "feature", LineageID: pending.Lineage.ID,
		PlanDecision: "approve", PlanRevision: 1, Providers: providers, Sink: sink,
		ApprovalKey: "wu3-plan-v1",
	}
	if _, err := svc.Run(ctx, approve); err != nil {
		t.Fatalf("approve v1: %v", err)
	}
	if implementer.CallCount() != 1 {
		t.Fatalf("the approved plan ran the implementer %d times, want 1", implementer.CallCount())
	}
	if pin, _ := pending.Lineage.PinnedTemplate(); pin != pin1 {
		t.Fatalf("the approval moved the pin: %#v", pin)
	}

	replay, err := svc.Run(ctx, approve)
	if err != nil || !replay.Replayed || implementer.CallCount() != 1 {
		t.Fatalf("replay = %#v, %v; implementer calls = %d, want the stored approval and no re-run",
			replay, err, implementer.CallCount())
	}

	// A new version is a new template: the v1 approval does not authorize it.
	nextProviders := governedProviders()
	nextImplementer := nextProviders[2].(*scriptedProvider)
	next, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: v2, Task: "feature", Providers: nextProviders, Sink: sink})
	if err != nil {
		t.Fatalf("Run v2: %v", err)
	}
	if !next.AwaitingPlanApproval || nextImplementer.CallCount() != 0 {
		t.Fatalf("v2 did not require its own plan approval: awaiting=%v implementer calls=%d",
			next.AwaitingPlanApproval, nextImplementer.CallCount())
	}
}

// TestDelegatedResumeNeedsTheOriginalTemplate covers the WU2 limit: RunDelegated
// rebuilds the FlowSpec from the request on every resume, and the lineage keeps
// only the pin (ADR 0043 D1/D3), never the template text. Decision: the caller
// preserves the original request fields while the instance lives. The pin
// detects a changed template; it cannot restore a lost one.
func TestDelegatedResumeNeedsTheOriginalTemplate(t *testing.T) {
	ctx := context.Background()
	sink := newMemorySink()
	svc := run_flow.NewService()
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "initial work", SessionID: "worker-session-1"}}}
	req := delegatedRequest(worker, &scriptedProvider{name: "mock"}, sink, &delegatedMaterializer{})
	req.RequireReviewApproval = true
	initial, err := svc.RunDelegated(ctx, req)
	if err != nil {
		t.Fatalf("initial RunDelegated: %v", err)
	}
	pin, ok := initial.Lineage.PinnedTemplate()
	if !ok || pin.Name != "delegate:implementer" {
		t.Fatalf("delegated pin = %#v ok=%v", pin, ok)
	}

	// The caller presents an edited template under the same identity.
	edited := req
	edited.ResumeLineageID = initial.Lineage.ID
	edited.WorkerProvider = &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "must not run", SessionID: "worker-session-1"}}}
	edited.ReviewerProvider = &scriptedProvider{name: "mock"}
	edited.ReviewPromptTemplate += " Cite evidence."
	_, err = svc.RunDelegated(ctx, edited)
	var drift *orchestration.FlowDriftError
	if !errors.As(err, &drift) {
		t.Fatalf("expected a typed drift error, got %v", err)
	}
	if drift.Pinned != pin || drift.Pinned.Hash == drift.Current.Hash {
		t.Fatalf("drift = %#v, want the pinned %#v and a different current hash", drift, pin)
	}
	if calls := edited.WorkerProvider.(*scriptedProvider).CallCount(); calls != 0 {
		t.Fatalf("the worker ran %d times under drift", calls)
	}

	// Preserving the original template is not only necessary but sufficient.
	preserved := req
	preserved.ResumeLineageID = initial.Lineage.ID
	preserved.WorkerProvider = &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "follow-up", SessionID: "worker-session-1"}}}
	preserved.ReviewerProvider = &scriptedProvider{name: "mock"}
	if _, err := svc.RunDelegated(ctx, preserved); err != nil {
		t.Fatalf("resume with the preserved template: %v", err)
	}
}
