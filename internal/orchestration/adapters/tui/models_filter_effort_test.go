package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestModelFilteringInTUI(t *testing.T) {
	catalog := []governance.ModelCatalogEntry{
		{ID: "junie/grok-4.5", Provider: "junie", Agent: "junie", DisplayName: "Grok 4.5"},
		{ID: "junie/grok-4.6", Provider: "junie", Agent: "junie", DisplayName: "Grok 4.6"},
		{ID: "junie/claude-sonnet-5", Provider: "junie", Agent: "junie", DisplayName: "Claude Sonnet 5"},
		{ID: "junie/claude-opus-4-8", Provider: "junie", Agent: "junie", DisplayName: "Claude Opus 4.8"},
		{ID: "junie/gemini-3-flash", Provider: "junie", Agent: "junie", DisplayName: "Gemini 3 Flash"},
	}

	stub := &checklistStub{
		available: catalog,
		lister: &checklistLister{
			source: governance.ModelSource{ID: "junie", Label: "junie", Live: true},
			models: map[string][]governance.ModelOffer{
				"junie": {
					{ID: "junie/grok-4.5"},
					{ID: "junie/grok-4.6"},
					{ID: "junie/claude-sonnet-5"},
					{ID: "junie/claude-opus-4-8"},
					{ID: "junie/gemini-3-flash"},
				},
			},
		},
	}

	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// Step into agents then into models for junie
	m = modelsKey(t, m, tea.KeyEnter) // agents
	m = modelsKey(t, m, tea.KeyEnter) // models
	m = modelsAnswered(t, m)

	if m.Models.Level != modelsLevelModels {
		t.Fatalf("expected modelsLevelModels, got %v", m.Models.Level)
	}

	view := m.View()
	if !strings.Contains(view, "junie/grok-4.5") || !strings.Contains(view, "junie/claude-sonnet-5") {
		t.Fatalf("expected all models in initial view, got:\n%s", view)
	}

	// Press '/' to activate filter mode
	m = modelsKey(t, m, tea.KeyRunes)
	// Send rune '/'
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = up.(Model)
	if !m.Models.Filtering {
		t.Fatalf("expected filtering to be active after '/'")
	}

	// Type "claude" into filter
	for _, r := range "claude" {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = up.(Model)
	}

	viewFiltered := m.View()
	if !strings.Contains(viewFiltered, "junie/claude-sonnet-5") {
		t.Fatalf("expected claude in filtered view, got:\n%s", viewFiltered)
	}
	if strings.Contains(viewFiltered, "junie/grok-4.5") {
		t.Fatalf("expected grok-4.5 to be excluded by filter, got:\n%s", viewFiltered)
	}

	// Press Esc to exit filter mode (retaining filter or clearing)
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = up.(Model)
	if m.Models.Filtering {
		t.Fatalf("expected filtering to be deactivated after esc")
	}
}

func TestEffortSubSelectionInTUI(t *testing.T) {
	catalog := []governance.ModelCatalogEntry{
		{ID: "gemini-4-neon-low", Provider: "gemini", Agent: "antigravity", DisplayName: "Gemini 4 Neon (Low)"},
		{ID: "gemini-4-neon-medium", Provider: "gemini", Agent: "antigravity", DisplayName: "Gemini 4 Neon (Medium)"},
		{ID: "gemini-4-neon-high", Provider: "gemini", Agent: "antigravity", DisplayName: "Gemini 4 Neon (High)"},
		{ID: "gemini-4-neon-xhigh", Provider: "gemini", Agent: "antigravity", DisplayName: "Gemini 4 Neon (XHigh)"},
		{ID: "gemini-pro-simple", Provider: "gemini", Agent: "antigravity", DisplayName: "Gemini Pro Simple"},
	}

	stub := &checklistStub{
		available: catalog,
		lister: &checklistLister{
			source: governance.ModelSource{ID: "antigravity", Label: "antigravity", Live: true},
			models: map[string][]governance.ModelOffer{
				"antigravity": {
					{ID: "gemini-4-neon-low"},
					{ID: "gemini-4-neon-medium"},
					{ID: "gemini-4-neon-high"},
					{ID: "gemini-4-neon-xhigh"},
					{ID: "gemini-pro-simple"},
				},
			},
		},
	}

	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// Step into agents -> models
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)

	if m.Models.Level != modelsLevelModels {
		t.Fatalf("expected modelsLevelModels, got %v", m.Models.Level)
	}

	// Models view should show base model "gemini-4-neon" and "(efforts: low, medium, high, xhigh)"
	view := m.View()
	if !strings.Contains(view, "gemini-4-neon") {
		t.Fatalf("expected base model 'gemini-4-neon' in view, got:\n%s", view)
	}
	if !strings.Contains(view, "efforts:") {
		t.Fatalf("expected efforts indicator in view, got:\n%s", view)
	}

	// Cursor is on gemini-4-neon (index 0). Press enter to choose effort
	m = modelsKey(t, m, tea.KeyEnter)
	if m.Models.Level != modelsLevelEffort {
		t.Fatalf("expected level to transition to modelsLevelEffort, got %v", m.Models.Level)
	}

	effortView := m.View()
	if !strings.Contains(effortView, "LOW") || !strings.Contains(effortView, "HIGH") {
		t.Fatalf("expected effort choices LOW and HIGH in view, got:\n%s", effortView)
	}

	// Navigate down to HIGH (index 2: low=0, medium=1, high=2)
	m = modelsKey(t, m, tea.KeyDown) // medium
	m = modelsKey(t, m, tea.KeyDown) // high

	// Press Enter to confirm selection
	m = modelsKey(t, m, tea.KeyEnter)

	// Should transition back to modelsLevelRoles
	if m.Models.Level != modelsLevelRoles {
		t.Fatalf("expected level to return to modelsLevelRoles, got %v", m.Models.Level)
	}

	// Check written assignment in stub
	if len(stub.written) == 0 {
		t.Fatalf("expected role assignment to be written, but written list is empty")
	}
	lastWritten := stub.written[len(stub.written)-1]
	if lastWritten.OrchestratorModel != "gemini-4-neon-high" {
		t.Fatalf("expected OrchestratorModel to be 'gemini-4-neon-high', got %q", lastWritten.OrchestratorModel)
	}
}
