package tui

import (
	"context"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// TestTheWizardSummaryDoesNotRunARetiredModel proves that the summary of the
// wizard does not ask MiniMax for a model the provider retired.
//
// The id was hardcoded, and the failure arrived at the API with a message
// nobody could act on.
func TestTheWizardSummaryDoesNotRunARetiredModel(t *testing.T) {
	config := &checklistStub{
		available:  []governance.ModelCatalogEntry{{ID: "MiniMax-M2.7", Provider: governance.ProviderMiniMax}},
		configured: governance.RoleAssignments{OrchestratorModel: "MiniMax-M2.7"},
	}

	model := wizardSummaryModel(context.Background(), config)
	if model == "MiniMax-Text-01" {
		t.Fatalf("the wizard summary runs the retired model %q", model)
	}
	if model != "MiniMax-M2.7" {
		t.Fatalf("the wizard summary runs %q, want the model of the orchestrator", model)
	}
}

// TestTheWizardSummaryLetsTheAdapterDecide proves that a model of another
// runtime is not sent to MiniMax: the adapter knows which models its
// provider serves, and the one it defaults to is one of them.
func TestTheWizardSummaryLetsTheAdapterDecide(t *testing.T) {
	config := &checklistStub{
		available:  []governance.ModelCatalogEntry{{ID: "claude-opus-4-8", Provider: governance.ProviderClaude}},
		configured: governance.RoleAssignments{OrchestratorModel: "claude-opus-4-8"},
	}

	model := wizardSummaryModel(context.Background(), config)
	if model != "" {
		t.Fatalf("the wizard summary runs %q, want the adapter to decide", model)
	}
}
