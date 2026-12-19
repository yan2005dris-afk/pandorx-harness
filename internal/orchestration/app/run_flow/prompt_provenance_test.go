package run_flow_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// manifestSink persists context manifests in a real content-addressed
// store next to the lineage it keeps in memory.
type manifestSink struct {
	*memorySink
	store *storage.ArtifactStore
}

func newManifestSink(t *testing.T) *manifestSink {
	store, err := storage.NewArtifactStore(t.TempDir(), run_flow.ContextManifestOwner)
	if err != nil {
		t.Fatalf("artifact store: %v", err)
	}
	return &manifestSink{memorySink: newMemorySink(), store: store}
}

func (s *manifestSink) SaveContextManifest(_ context.Context, pkg *run_flow.ContextPackage) (sdomain.ArtifactRef, error) {
	raw, err := json.Marshal(pkg)
	if err != nil {
		return sdomain.ArtifactRef{}, err
	}
	return s.store.Write(run_flow.ContextManifestMediaType, raw)
}

func (s *manifestSink) Resolve(ctx context.Context, ref sdomain.ArtifactRef) ([]byte, error) {
	return s.store.Resolve(ctx, ref)
}

// refProbeRun runs the reference probe flow and returns its providers.
func refProbeRun(t *testing.T, sink run_flow.LineageSink, task string) (*run_flow.RunFlowResult, *probeProvider, *probeProvider) {
	t.Helper()
	a := &probeProvider{name: "a", resp: []run_flow.ProviderResponse{{Output: refProbeOrchMarker, DurationMs: 10}}}
	b := &probeProvider{name: "b", resp: []run_flow.ProviderResponse{{Output: "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + refProbeImplMarker, DurationMs: 10}}}
	empty := run_flow.ProviderResponse{Output: "lens output", DurationMs: 10}
	c := &probeProvider{name: "c", resp: []run_flow.ProviderResponse{empty, empty, empty, empty}}
	res, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: refProbeSpec(t), Task: task, StorePath: refProbeStore,
		Providers: []run_flow.Provider{a, b, c}, Sink: sink,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res, a, b
}

// TestTheStepSealsTheManifestItSent is the probe of S6: a step that froze a
// manifest seals its prompt hash and links the stored manifest; a step
// without one records the hash of the prompt it sent, never of its input.
func TestTheStepSealsTheManifestItSent(t *testing.T) {
	sink := newManifestSink(t)
	registry := sdomain.NewArtifactResolverRegistry()
	if err := registry.Register(run_flow.ContextManifestOwner, sink); err != nil {
		t.Fatalf("register manifest owner: %v", err)
	}
	res, a, b := refProbeRun(t, sink, "the task")

	orchestrator := res.Lineage.Steps[0]
	if orchestrator.PackageID != "" || orchestrator.PackageRef != nil {
		t.Errorf("a step without an assembled manifest linked one: %+v", orchestrator)
	}
	if want := run_flow.HashPrompt(a.promptAt(t, 0)); orchestrator.PromptHash != want {
		t.Errorf("orchestrator attests %s, want the hash of its prompt %s", orchestrator.PromptHash, want)
	}

	for _, step := range res.Lineage.Steps[1:] {
		if err := step.Verify(); err != nil {
			t.Fatalf("step %s does not verify: %v", step.StepID, err)
		}
		if step.PackageID == "" || step.PackageRef == nil {
			t.Fatalf("step %s did not record the manifest it ran with", step.StepID)
		}
		pkg, err := run_flow.ContextManifestOf(context.Background(), registry, step)
		if err != nil {
			t.Fatalf("read the manifest of %s: %v", step.StepID, err)
		}
		if pkg.PromptHash != step.PromptHash || pkg.PackageID != step.PackageID {
			t.Errorf("step %s seals %s/%s but its manifest is %s/%s", step.StepID, step.PackageID, step.PromptHash, pkg.PackageID, pkg.PromptHash)
		}
	}

	// The stored manifest is the one the provider saw, with no block content.
	implStep := res.Lineage.Steps[1]
	got, err := run_flow.ContextManifestOf(context.Background(), registry, implStep)
	if err != nil {
		t.Fatalf("read the implementer manifest: %v", err)
	}
	if want := b.pkgs[0]; got.PackageID != want.PackageID || got.PromptHash != want.PromptHash {
		t.Errorf("stored manifest = %s/%s, sent = %s/%s", got.PackageID, got.PromptHash, want.PackageID, want.PromptHash)
	}
	raw, err := sink.Resolve(context.Background(), *implStep.PackageRef)
	if err != nil {
		t.Fatalf("resolve the implementer manifest: %v", err)
	}
	for _, content := range []string{b.promptAt(t, 0), refProbeImplMarker, "Implement:"} {
		if strings.Contains(string(raw), content) {
			t.Errorf("the stored manifest carries block content %q", content)
		}
	}

	// Equal prompt bytes keep the hash; different bytes change it.
	first, _, _ := refProbeRun(t, newMemorySink(), "the task")
	second, _, _ := refProbeRun(t, newMemorySink(), "the task")
	other, _, _ := refProbeRun(t, newMemorySink(), "another task")
	hash := func(res *run_flow.RunFlowResult) string { return res.Lineage.Steps[0].PromptHash }
	if hash(first) != hash(second) {
		t.Errorf("equal prompts hashed differently: %s != %s", hash(first), hash(second))
	}
	if hash(first) == hash(other) {
		t.Errorf("different prompts kept the same hash %s", hash(first))
	}
}

// TestTheMissingManifestIsATypedError pins that absence is a typed error,
// never an empty manifest.
func TestTheMissingManifestIsATypedError(t *testing.T) {
	registry := sdomain.NewArtifactResolverRegistry()
	if err := registry.Register(run_flow.ContextManifestOwner, newManifestSink(t)); err != nil {
		t.Fatalf("register manifest owner: %v", err)
	}
	legacy := &orchestration.StepRecord{StepID: "s_legacy"}
	if _, err := run_flow.ContextManifestOf(context.Background(), registry, legacy); !errors.Is(err, run_flow.ErrContextManifestMissing) {
		t.Errorf("legacy step error = %v, want ErrContextManifestMissing", err)
	}
	gone, err := sdomain.NewArtifactRef(run_flow.ContextManifestOwner, run_flow.ContextManifestMediaType, []byte("never stored"), time.Now().UTC())
	if err != nil {
		t.Fatalf("build reference: %v", err)
	}
	broken := &orchestration.StepRecord{StepID: "s_broken", PackageID: "pkg_broken", PackageRef: &gone}
	if _, err := run_flow.ContextManifestOf(context.Background(), registry, broken); !errors.Is(err, sdomain.ErrArtifactNotFound) {
		t.Errorf("missing artifact error = %v, want ErrArtifactNotFound", err)
	}
}
