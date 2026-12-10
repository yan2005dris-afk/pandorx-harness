package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// modeChecklistStub extends checklistStub to allow setting provider modes.
type modeChecklistStub struct {
	checklistStub
	modes map[string]string
}

func (s *modeChecklistStub) GetProviderMode(_ context.Context, provider string) (string, error) {
	if s.modes != nil {
		return s.modes[provider], nil
	}
	return "", nil
}

func (s *modeChecklistStub) SetProviderMode(_ context.Context, provider, mode string) error {
	if s.modes == nil {
		s.modes = make(map[string]string)
	}
	s.modes[provider] = mode
	return nil
}

func TestAgentOfferLineShowsModeBadgeOnlyForAlternativeTransports(t *testing.T) {
	tests := []struct {
		name          string
		offer         governance.AgentOffer
		mode          string
		wantLabel     string
		dontWantLabel string
	}{
		{
			name: "claude in cli mode shows [CLI]",
			offer: governance.AgentOffer{
				Agent:       governance.AgentClaude,
				DisplayName: "Claude Code",
				Provider:    governance.ProviderClaude,
			},
			mode:          "cli",
			wantLabel:     "[CLI]",
			dontWantLabel: "[API]",
		},
		{
			name: "claude in api mode shows [API]",
			offer: governance.AgentOffer{
				Agent:       governance.AgentClaude,
				DisplayName: "Claude Code",
				Provider:    governance.ProviderClaude,
			},
			mode:          "api",
			wantLabel:     "[API]",
			dontWantLabel: "[CLI]",
		},
		{
			name: "minimax in cli mode shows [CLI]",
			offer: governance.AgentOffer{
				Agent:       governance.AgentMCode,
				DisplayName: "MiniMax Code",
				Provider:    governance.ProviderMiniMax,
			},
			mode:          "cli",
			wantLabel:     "[CLI]",
			dontWantLabel: "[API]",
		},
		{
			name: "minimax in api mode shows [API]",
			offer: governance.AgentOffer{
				Agent:       governance.AgentMCode,
				DisplayName: "MiniMax Code",
				Provider:    governance.ProviderMiniMax,
			},
			mode:          "api",
			wantLabel:     "[API]",
			dontWantLabel: "[CLI]",
		},
		{
			name: "codex has no alternative and shows neither badge",
			offer: governance.AgentOffer{
				Agent:       governance.AgentCodex,
				DisplayName: "Codex CLI",
				Provider:    governance.ProviderCodex,
			},
			mode:          "cli",
			wantLabel:     "",
			dontWantLabel: "[CLI]",
		},
		{
			name: "antigravity has no alternative and shows neither badge",
			offer: governance.AgentOffer{
				Agent:       governance.AgentAntigravity,
				DisplayName: "Antigravity CLI",
				Provider:    governance.ProviderAntigravity,
			},
			mode:          "cli",
			wantLabel:     "",
			dontWantLabel: "[CLI]",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			line := agentOfferLine(tc.offer, false, tc.mode)
			if tc.wantLabel != "" && !strings.Contains(line, tc.wantLabel) {
				t.Errorf("agentOfferLine() = %q, expected to contain %q", line, tc.wantLabel)
			}
			if tc.dontWantLabel != "" && strings.Contains(line, tc.dontWantLabel) {
				t.Errorf("agentOfferLine() = %q, expected NOT to contain %q", line, tc.dontWantLabel)
			}
		})
	}
}

func TestModelsScreenLoadsAndDisplaysAgentMode(t *testing.T) {
	orig := cliInstalled
	cliInstalled = func(providerID string) bool {
		return providerID == "claude" || providerID == "minimax"
	}
	defer func() { cliInstalled = orig }()

	stub := &modeChecklistStub{
		checklistStub: checklistStub{
			available: checklistCatalog(),
		},
		modes: map[string]string{
			"claude":  "cli",
			"minimax": "api",
		},
	}

	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// Step from roles into agents level
	m = modelsKey(t, m, tea.KeyEnter)
	if m.Models.Level != modelsLevelAgents {
		t.Fatalf("expected level %v, got %v", modelsLevelAgents, m.Models.Level)
	}

	view := m.View()
	// Claude should show [CLI]
	if !strings.Contains(view, "claude") || !strings.Contains(view, "[CLI]") {
		t.Errorf("expected Claude to show [CLI] in view:\n%s", view)
	}
	// MiniMax (mcode) should show [API]
	if !strings.Contains(view, "mcode") || !strings.Contains(view, "[API]") {
		t.Errorf("expected MiniMax Code (mcode) to show [API] in view:\n%s", view)
	}
	// Codex and Antigravity should not show mode badges
	if strings.Contains(view, "codex") && strings.Contains(view, "codex  (Codex CLI)  [") {
		t.Errorf("expected Codex not to have mode badge in view:\n%s", view)
	}
	if strings.Contains(view, "antigravity") && strings.Contains(view, "antigravity  (Antigravity CLI)  [") {
		t.Errorf("expected Antigravity not to have mode badge in view:\n%s", view)
	}
}
