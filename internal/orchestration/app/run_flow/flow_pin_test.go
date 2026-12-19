package run_flow_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// versionedPlannerSpec is the planner flow of the checkpoint tests with a
// published identity, so the lineage can pin it.
func versionedPlannerSpec(t *testing.T) *orchestration.FlowSpec {
	t.Helper()
	spec, err := orchestration.ParseFlowSpec([]byte(plannerFlowYAML))
	if err != nil {
		t.Fatalf("parse flow: %v", err)
	}
	spec.Schema = orchestration.FlowSchemaV1
	spec.Version = "1"
	if err := spec.Validate(); err != nil {
		t.Fatalf("validate flow: %v", err)
	}
	return spec
}

func editedFlow(t *testing.T, spec *orchestration.FlowSpec, edit func(*orchestration.FlowSpec)) *orchestration.FlowSpec {
	t.Helper()
	edited := *spec
	edited.Steps = append([]orchestration.StepSpec(nil), spec.Steps...)
	edit(&edited)
	if err := edited.Validate(); err != nil {
		t.Fatalf("validate edited flow: %v", err)
	}
	return &edited
}

// pinnedFlowProviders returns a fresh cast for one run of the planner flow.
func pinnedFlowProviders() []run_flow.Provider {
	return []run_flow.Provider{
		&scriptedProvider{name: "coordinator", resp: []run_flow.ProviderResponse{{Output: "coordination"}}},
		&scriptedProvider{name: "planner", resp: []run_flow.ProviderResponse{{Output: "plan revision 1"}}},
		&scriptedProvider{name: "implementer", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\nimplementation"}}},
		&scriptedProvider{name: "reviewer", resp: []run_flow.ProviderResponse{{Output: "ok"}, {Output: "ok"}, {Output: "ok"}, {Output: "ok"}}},
	}
}

func TestResumeRequiresThePinnedFlow(t *testing.T) {
	ctx := context.Background()
	spec := versionedPlannerSpec(t)
	sink := newMemorySink()
	svc := run_flow.NewService()
	pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: pinnedFlowProviders(), Sink: sink})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want, err := spec.Pin()
	if err != nil {
		t.Fatal(err)
	}
	if pin, ok := pending.Lineage.PinnedTemplate(); !ok || pin != want {
		t.Fatalf("a new lineage pinned %#v ok=%v, want %#v", pin, ok, want)
	}

	// The same template resumes, and the receipt attests the pin.
	completed, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", LineageID: pending.Lineage.ID,
		PlanDecision: "approve", PlanRevision: 1, Providers: pinnedFlowProviders(), Sink: sink,
	})
	if err != nil {
		t.Fatalf("resume with the same template: %v", err)
	}
	if completed.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal state = %q, want approved", completed.TerminalState)
	}
	if pin, _ := completed.Lineage.PinnedTemplate(); pin != want {
		t.Fatalf("the pin changed across the resume: %#v", pin)
	}
	if got := completed.Receipt.PolicyHash; got != want.Hash {
		t.Fatalf("PolicyHash = %s, want the pinned %s", got, want.Hash)
	}

	// A new version and edited content under the same identity are drift and
	// never reach the providers.
	for _, edit := range []func(*orchestration.FlowSpec){
		func(f *orchestration.FlowSpec) { f.Version = "2" },
		func(f *orchestration.FlowSpec) { f.Steps[1].PromptTemplate += " (edited in place)" },
	} {
		providers := pinnedFlowProviders()
		implementer := providers[2].(*scriptedProvider)
		_, err := svc.Run(ctx, run_flow.RunFlowRequest{
			FlowSpec: editedFlow(t, spec, edit), Task: "feature", LineageID: pending.Lineage.ID,
			PlanDecision: "approve", PlanRevision: 1, Providers: providers, Sink: sink,
		})
		var drift *orchestration.FlowDriftError
		if !errors.As(err, &drift) {
			t.Fatalf("expected a typed drift error, got %v", err)
		}
		if drift.Pinned != want || drift.Pinned.Hash == drift.Current.Hash {
			t.Fatalf("drift = %#v, want the pinned %#v and a different current hash", drift, want)
		}
		if implementer.CallCount() != 0 {
			t.Fatalf("the implementer ran %d times under drift", implementer.CallCount())
		}
	}
}

// TestLegacyLineageAdoptsItsPinOnce covers ADR 0043 D4 against the real store:
// the first resume writes the pin durably and later resumes only verify it.
func TestLegacyLineageAdoptsItsPinOnce(t *testing.T) {
	ctx := context.Background()
	spec := versionedPlannerSpec(t)
	sink, err := orchsqlite.Open(filepath.Join(t.TempDir(), "lineage.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer sink.Close()
	svc := run_flow.NewService()
	pending, err := svc.Run(ctx, run_flow.RunFlowRequest{FlowSpec: spec, Task: "feature", Providers: pinnedFlowProviders(), Sink: sink})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Simulate a lineage persisted before the pin contract.
	legacy, err := sink.Load(ctx, pending.Lineage.ID)
	if err != nil {
		t.Fatal(err)
	}
	legacy.FlowSchema, legacy.FlowVersion, legacy.FlowHash = "", "", ""
	if err := sink.Save(ctx, legacy); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "feature", LineageID: legacy.ID,
		PlanDecision: "approve", PlanRevision: 1, Providers: pinnedFlowProviders(), Sink: sink,
	}); err != nil {
		t.Fatalf("resume a legacy lineage: %v", err)
	}
	want, _ := spec.Pin()
	stored, err := sink.Load(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pin, ok := stored.PinnedTemplate(); !ok || pin != want {
		t.Fatalf("the adopted pin was not persisted: %#v ok=%v", pin, ok)
	}

	// Once adopted, a different template is rejected and never re-pinned.
	other := editedFlow(t, spec, func(f *orchestration.FlowSpec) { f.Version = "2" })
	_, err = svc.Run(ctx, run_flow.RunFlowRequest{
		FlowSpec: other, Task: "feature", LineageID: legacy.ID,
		PlanDecision: "approve", PlanRevision: 1, Providers: pinnedFlowProviders(), Sink: sink,
	})
	var drift *orchestration.FlowDriftError
	if !errors.As(err, &drift) {
		t.Fatalf("expected a typed drift error after adoption, got %v", err)
	}
}

func TestDelegatedResumeRequiresTheSameFlowContent(t *testing.T) {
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
	if !ok || pin.Name != "delegate:implementer" || pin.Hash == "" {
		t.Fatalf("delegated pin = %#v ok=%v", pin, ok)
	}

	// The same request resumes: the identity is constant and the hash matches.
	resume := req
	resume.ResumeLineageID = initial.Lineage.ID
	resume.WorkerProvider = &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "follow-up", SessionID: "worker-session-1"}}}
	resume.ReviewerProvider = &scriptedProvider{name: "mock"}
	if _, err := svc.RunDelegated(ctx, resume); err != nil {
		t.Fatalf("resume with the same template: %v", err)
	}

	// Same identity, different content: the hash is what detects the drift.
	drifted := resume
	drifted.WorkerProvider = &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{{Output: "must not run"}}}
	drifted.ReviewerProvider = &scriptedProvider{name: "mock"}
	drifted.ReviewPromptTemplate += " (edited in place)"
	_, err = svc.RunDelegated(ctx, drifted)
	var drift *orchestration.FlowDriftError
	if !errors.As(err, &drift) {
		t.Fatalf("expected a typed drift error, got %v", err)
	}
	if drift.Pinned.Hash == drift.Current.Hash {
		t.Fatal("the drift error does not name the two content hashes")
	}
	if calls := drifted.WorkerProvider.(*scriptedProvider).CallCount(); calls != 0 {
		t.Fatalf("the worker ran %d times under drift", calls)
	}
}
