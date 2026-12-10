package tui

import (
	"context"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// TestKnownProvidersCLIOnly reports cli when the binary is on PATH and no key is saved.
func TestKnownProvidersCLIOnly(t *testing.T) {
	orig := cliInstalled
	cliInstalled = func(string) bool { return true }
	defer func() { cliInstalled = orig }()

	m := New(nil)
	m.Config = &stubConfig{}

	providers := m.knownProviders()
	claude := findProvider(providers, "claude")
	if claude == nil {
		t.Fatal("claude provider not found")
	}
	if !claude.HasCLI {
		t.Error("expected HasCLI for claude")
	}
	if !contains(claude.AvailableModes, "cli") {
		t.Errorf("expected AvailableModes to include cli, got %v", claude.AvailableModes)
	}
	if claude.ActiveMode != "cli" {
		t.Errorf("expected ActiveMode=cli, got %q", claude.ActiveMode)
	}
}

// TestKnownProvidersAPIOnly reports api when only a key is saved (no CLI binary).
func TestKnownProvidersAPIOnly(t *testing.T) {
	orig := cliInstalled
	cliInstalled = func(string) bool { return false }
	defer func() { cliInstalled = orig }()

	m := New(nil)
	m.Config = &stubConfig{keys: map[string]string{"claude": "sk-ant-xxx"}}

	providers := m.knownProviders()
	claude := findProvider(providers, "claude")
	if claude == nil {
		t.Fatal("claude provider not found")
	}
	if claude.HasCLI {
		t.Error("expected no HasCLI when binary is not on PATH")
	}
	if !contains(claude.AvailableModes, "api") {
		t.Errorf("expected AvailableModes to include api, got %v", claude.AvailableModes)
	}
	if claude.ActiveMode != "api" {
		t.Errorf("expected ActiveMode=api, got %q", claude.ActiveMode)
	}
}

// TestKnownProvidersBothPrefersCLI prefers cli when both binary and key exist and no decision is saved.
func TestKnownProvidersBothPrefersCLI(t *testing.T) {
	orig := cliInstalled
	cliInstalled = func(string) bool { return true }
	defer func() { cliInstalled = orig }()

	m := New(nil)
	m.Config = &stubConfig{keys: map[string]string{"claude": "sk-ant-xxx"}}

	providers := m.knownProviders()
	claude := findProvider(providers, "claude")
	if !contains(claude.AvailableModes, "cli") || !contains(claude.AvailableModes, "api") {
		t.Errorf("expected AvailableModes=[cli api], got %v", claude.AvailableModes)
	}
	if claude.ActiveMode != "cli" {
		t.Errorf("expected ActiveMode=cli (preferred), got %q", claude.ActiveMode)
	}
}

// TestKnownProvidersSavedModeWins respects a saved provider mode over the default.
func TestKnownProvidersSavedModeWins(t *testing.T) {
	orig := cliInstalled
	cliInstalled = func(string) bool { return true }
	defer func() { cliInstalled = orig }()

	m := New(nil)
	sc := &stubConfig{keys: map[string]string{"claude": "sk-ant-xxx"}}
	if err := sc.SetProviderMode(context.Background(), "claude", "api"); err != nil {
		t.Fatalf("SetProviderMode: %v", err)
	}
	m.Config = sc

	providers := m.knownProviders()
	claude := findProvider(providers, "claude")
	if claude.ActiveMode != "api" {
		t.Errorf("expected ActiveMode=api (saved decision), got %q", claude.ActiveMode)
	}
}

// TestKnownProvidersGeminiNoCLI has no CLI binary for gemini (API-only provider).
func TestKnownProvidersGeminiNoCLI(t *testing.T) {
	orig := cliInstalled
	cliInstalled = func(string) bool { return false }
	defer func() { cliInstalled = orig }()

	m := New(nil)
	m.Config = &stubConfig{}

	providers := m.knownProviders()
	gemini := findProvider(providers, "gemini")
	if gemini == nil {
		t.Fatal("gemini provider not found")
	}
	if gemini.HasCLI {
		t.Error("expected no HasCLI for gemini (no binary mapped)")
	}
	if !contains(gemini.AvailableModes, "api") {
		t.Errorf("expected AvailableModes to include api, got %v", gemini.AvailableModes)
	}
	if gemini.ActiveMode != "api" {
		t.Errorf("expected ActiveMode=api for undecided gemini without CLI, got %q", gemini.ActiveMode)
	}
}

func findProvider(providers []ProviderItem, id string) *ProviderItem {
	for i := range providers {
		if providers[i].ID == id {
			return &providers[i]
		}
	}
	return nil
}

func contains(modes []string, mode string) bool {
	for _, m := range modes {
		if m == mode {
			return true
		}
	}
	return false
}

var _ = governance.ProviderClaude
