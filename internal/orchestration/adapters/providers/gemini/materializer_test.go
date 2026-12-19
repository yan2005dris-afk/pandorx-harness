package gemini

import (
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestMaterializeCapabilities_NilRecords(t *testing.T) {
	got, err := materializeCapabilities("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Cleanup == nil {
		t.Fatal("cleanup should not be nil")
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestMaterializeCapabilities_WithRecords(t *testing.T) {
	got, err := materializeCapabilities("", &run_flow.CapabilityRecords{
		Profile: governance.AgentProfile{ID: "implementer", Version: "1.0.0"},
		Skills:  []governance.Skill{{ID: "review", Description: "Review", Source: "catalog"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Cleanup == nil {
		t.Fatal("cleanup should not be nil")
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestProviderCapabilities(t *testing.T) {
	p := New(NewHTTPAPIStrategy(""))
	if caps := p.ProviderCapabilities(); caps != (run_flow.ProviderCapabilitySet{}) {
		t.Errorf("Capabilities = %#v, want none: the HTTP strategy does not materialize records", caps)
	}
}
