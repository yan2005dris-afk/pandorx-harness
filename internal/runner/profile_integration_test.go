package runner_test

import (
	"context"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"sync"
	"testing"
)

type profileResolver struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (r *profileResolver) ResolveProfile(_ context.Context, id string) (capabilities.ResolvedCapabilities, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, id)
	if r.err != nil {
		return capabilities.ResolvedCapabilities{}, r.err
	}
	return capabilities.ResolvedCapabilities{ProfileID: id, ProfileVersion: "1"}, nil
}

type capabilityProvider struct {
	name  string
	mu    sync.Mutex
	seen  []capabilities.ResolvedCapabilities
	calls int
}

func (p *capabilityProvider) Name() string { return p.name }
func (p *capabilityProvider) Complete(_ context.Context, req runner.ProviderRequest) (runner.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.seen = append(p.seen, req.Capabilities)
	output := fmt.Sprintf("%s output", p.name)
	if p.name == "b" {
		output = "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + output
	}
	return runner.ProviderResponse{Output: output}, nil
}
func (p *capabilityProvider) CountChangedLines(_, _ string) int { return 0 }

func TestProfileResolutionOncePropagationAndProvenance(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	for i := range spec.Providers {
		spec.Providers[i].ProfileID = "shared-profile"
	}
	resolver := &profileResolver{}
	pa, pb, pc := &capabilityProvider{name: "a"}, &capabilityProvider{name: "b"}, &capabilityProvider{name: "c"}
	sink := newMemorySink()
	result, err := runner.NewRunFlowService().Run(context.Background(), runner.RunFlowRequest{
		FlowSpec: spec, Task: "task", Providers: []runner.Provider{pa, pb, pc},
		CapabilityResolver: resolver, Sink: sink,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolver.calls) != 1 || resolver.calls[0] != "shared-profile" {
		t.Fatalf("resolver calls = %v, want one shared-profile call", resolver.calls)
	}
	for _, p := range []*capabilityProvider{pa, pb, pc} {
		for _, got := range p.seen {
			if got.ProfileID != "shared-profile" || got.ProfileVersion != "1" {
				t.Fatalf("provider %s got capabilities %#v", p.name, got)
			}
		}
	}
	if len(result.Lineage.ResolvedCapabilities) != 1 || len(result.Receipt.ResolvedCapabilities) != 1 {
		t.Fatalf("provenance not preserved: lineage=%d receipt=%d", len(result.Lineage.ResolvedCapabilities), len(result.Receipt.ResolvedCapabilities))
	}
}

func TestProfileResolutionFailsBeforeProviderExecution(t *testing.T) {
	spec, err := orchestration.ParseFlowSpec([]byte(flowYAML))
	if err != nil {
		t.Fatal(err)
	}
	spec.Providers[0].ProfileID = "missing"
	resolver := &profileResolver{err: fmt.Errorf("not found")}
	p := &capabilityProvider{name: "a"}
	_, err = runner.NewRunFlowService().Run(context.Background(), runner.RunFlowRequest{
		FlowSpec: spec, Task: "task", Providers: []runner.Provider{p},
		CapabilityResolver: resolver, Sink: newMemorySink(),
	})
	if err == nil || p.calls != 0 {
		t.Fatalf("err=%v provider calls=%d, want resolution failure before provider", err, p.calls)
	}
}
