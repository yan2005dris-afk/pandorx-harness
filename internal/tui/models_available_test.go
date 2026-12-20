package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// availableStub is a configuration that knows two catalogs: the one the
// machine knows and the one it can pay for.
type availableStub struct {
	known     []config.ModelCatalogEntry
	available []config.ModelCatalogEntry
}

func (s *availableStub) SetAPIKey(context.Context, string, string) error { return nil }

func (s *availableStub) DeleteAPIKey(context.Context, string) error { return nil }

func (s *availableStub) GetAPIKey(context.Context, string) (string, error)        { return "", nil }
func (s *availableStub) GetMultiProviderDelegation(context.Context) (bool, error) { return true, nil }
func (s *availableStub) SetMultiProviderDelegation(context.Context, bool) error   { return nil }
func (s *availableStub) GetRoleAssignments(context.Context) (config.RoleAssignments, error) {
	return config.RoleAssignments{}, nil
}

func (s *availableStub) GetConfiguredRoleAssignments(context.Context) (config.RoleAssignments, error) {
	return config.RoleAssignments{}, nil
}

func (s *availableStub) SetRoleAssignments(context.Context, config.RoleAssignments) error {
	return nil
}

func (s *availableStub) GetCombinedCatalog(context.Context) ([]config.ModelCatalogEntry, error) {
	return s.known, nil
}

func (s *availableStub) GetAvailableModels(context.Context) ([]config.ModelCatalogEntry, error) {
	return s.available, nil
}

// AddCustomModel registers a model the machine does not know.
func (s *availableStub) AddCustomModel(context.Context, config.ModelCatalogEntry) error {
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
		known: []config.ModelCatalogEntry{
			{ID: "gpt-4o", Provider: config.ProviderOpenAI},
			{ID: "claude-opus-4-8", Provider: config.ProviderClaude, Agent: config.AgentClaude},
		},
		available: []config.ModelCatalogEntry{
			{ID: "claude-opus-4-8", Provider: config.ProviderClaude, Agent: config.AgentClaude},
		},
	}
	m.Screen = ScreenModels

	got := modelsLoaded(t, m)
	if len(got.Models.Offers) != 1 {
		t.Fatalf("the screen offers %d agents, want 1", len(got.Models.Offers))
	}
	offer := got.Models.Offers[0]
	if offer.Agent != config.AgentClaude {
		t.Fatalf("the screen offers the agent %q, want %q", offer.Agent, config.AgentClaude)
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
