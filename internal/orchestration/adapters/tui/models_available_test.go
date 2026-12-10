package tui

import (
	"context"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// availableStub is a configuration that knows two catalogs: the one the
// machine knows and the one it can pay for.
type availableStub struct {
	known     []governance.ModelCatalogEntry
	available []governance.ModelCatalogEntry
}

func (s *availableStub) SetAPIKey(context.Context, string, string) error { return nil }

func (s *availableStub) DeleteAPIKey(context.Context, string) error { return nil }

func (s *availableStub) GetAPIKey(context.Context, string) (string, error)        { return "", nil }
func (s *availableStub) GetMultiProviderDelegation(context.Context) (bool, error) { return true, nil }
func (s *availableStub) SetMultiProviderDelegation(context.Context, bool) error   { return nil }
func (s *availableStub) GetRoleAssignments(context.Context) (governance.RoleAssignments, error) {
	return governance.RoleAssignments{}, nil
}

func (s *availableStub) GetConfiguredRoleAssignments(context.Context) (governance.RoleAssignments, error) {
	return governance.RoleAssignments{}, nil
}

func (s *availableStub) SetRoleAssignments(context.Context, governance.RoleAssignments) error {
	return nil
}

func (s *availableStub) GetCombinedCatalog(context.Context) ([]governance.ModelCatalogEntry, error) {
	return s.known, nil
}

func (s *availableStub) GetAvailableModels(context.Context) ([]governance.ModelCatalogEntry, error) {
	return s.available, nil
}

// AddCustomModel registers a model the machine does not know.
func (s *availableStub) AddCustomModel(context.Context, governance.ModelCatalogEntry) error {
	return nil
}

// GetProviderMode / SetProviderMode are not exercised by the available
// models screen: no-op here to satisfy the Configurator port.
func (s *availableStub) GetProviderMode(context.Context, string) (string, error) { return "", nil }
func (s *availableStub) SetProviderMode(context.Context, string, string) error   { return nil }

// TestTheModelsScreenOffersOnlyTheModelsTheMachineCanPayFor checks that the
// screen offers the models the machine can pay for, grouped by the agent
// that runs them.
func TestTheModelsScreenOffersOnlyTheModelsTheMachineCanPayFor(t *testing.T) {
	m := New(nil)
	m.Config = &availableStub{
		known: []governance.ModelCatalogEntry{
			{ID: "gpt-4o", Provider: governance.ProviderOpenAI},
			{ID: "claude-opus-4-8", Provider: governance.ProviderClaude, Agent: governance.AgentClaude},
		},
		available: []governance.ModelCatalogEntry{
			{ID: "claude-opus-4-8", Provider: governance.ProviderClaude, Agent: governance.AgentClaude},
		},
	}
	m.Screen = ScreenModels

	got := modelsLoaded(t, m)
	if len(got.Models.Offers) != 1 {
		t.Fatalf("the screen offers %d agents, want 1", len(got.Models.Offers))
	}
	offer := got.Models.Offers[0]
	if offer.Agent != governance.AgentClaude {
		t.Fatalf("the screen offers the agent %q, want %q", offer.Agent, governance.AgentClaude)
	}
	if len(offer.Models) != 1 || offer.Models[0].ID != "claude-opus-4-8" {
		t.Fatalf("the screen offered %v, want only the models the machine can pay for", offer.Models)
	}
}

func TestTheModelsScreenSaysWhyThereAreNoModels(t *testing.T) {
	m := New(nil)
	m.Config = &availableStub{}
	m.Screen = ScreenModels

	got := modelsLoaded(t, m)
	view := got.View()
	if !strings.Contains(view, "No hay modelos disponibles") {
		t.Fatalf("the screen did not say why there are no models:\n%s", view)
	}
}
