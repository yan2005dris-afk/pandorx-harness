package list_agents

import (
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

func TestServiceDescriptors(t *testing.T) {
	descriptors := []agents.Descriptor{
		{ID: agents.AgentClaude, DisplayName: "Claude Code", Binaries: []string{"claude"}},
		{ID: agents.AgentCodex, DisplayName: "Codex", Binaries: []string{"codex"}},
	}

	svc := NewService(descriptors)
	got := svc.Descriptors()
	if len(got) != 2 {
		t.Fatalf("expected 2 descriptors, got %d", len(got))
	}
	if got[0].ID != agents.AgentClaude || got[1].ID != agents.AgentCodex {
		t.Errorf("unexpected descriptors: %+v", got)
	}

	// Verify mutating returned slice does not mutate service internal state
	got[0].ID = "modified"
	gotAgain := svc.Descriptors()
	if gotAgain[0].ID == "modified" {
		t.Error("service internal slice was mutated")
	}
}
