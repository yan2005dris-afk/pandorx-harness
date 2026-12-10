package run_flow_test

import (
	"context"
	"fmt"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"sync"
	"testing"
)

type profileResolver struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (r *profileResolver) ResolveProfile(_ context.Context, id string) (governance.ResolvedCapabilities, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, id)
	if r.err != nil {
		return governance.ResolvedCapabilities{}, r.err
	}
	return governance.ResolvedCapabilities{ProfileID: id, ProfileVersion: "1"}, nil
}

type capabilityProvider struct {
	name  string
	mu    sync.Mutex
	seen  []governance.ResolvedCapabilities
	calls int
}

func (p *capabilityProvider) Name() string { return p.name }
func (p *capabilityProvider) Complete(_ context.Context, req run_flow.ProviderRequest) (run_flow.ProviderResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.seen = append(p.seen, req.Capabilities)
	output := fmt.Sprintf("%s output", p.name)
	if p.name == "b" {
		output = "## Specs cubiertas\n- S1 [x]\n\n## Archivos\n- code.go\n\n## Verificación\n- go test ./... -count=1 → ok\n\n" + output
	}
	return run_flow.ProviderResponse{Output: output}, nil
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
	result, err := run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task", Providers: []run_flow.Provider{pa, pb, pc},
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
	_, err = run_flow.NewService().Run(context.Background(), run_flow.RunFlowRequest{
		FlowSpec: spec, Task: "task", Providers: []run_flow.Provider{p},
		CapabilityResolver: resolver, Sink: newMemorySink(),
	})
	if err == nil || p.calls != 0 {
		t.Fatalf("err=%v provider calls=%d, want resolution failure before provider", err, p.calls)
	}
}
