package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type navigationConfigStub struct{ enabled map[string]bool }

func (s *navigationConfigStub) NavigationSettings() (map[string]bool, error) {
	return s.enabled, nil
}

func (s *navigationConfigStub) SetNavigationLanguage(language string, enabled bool) error {
	s.enabled[language] = enabled
	return nil
}

func (*navigationConfigStub) LanguageServerAvailable(language string) bool { return language == "go" }

func TestNavigationScreenTogglesOneLanguage(t *testing.T) {
	config := &navigationConfigStub{enabled: make(map[string]bool)}
	model := New(nil)
	model.NavigationConfig = config
	model.Menu.Picker.Cursor = menuNavigation
	next, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next, _ = next.Update(cmd())
	if !strings.Contains(next.View(), "Go · desactivado · disponible") {
		t.Fatalf("unexpected initial screen: %s", next.View())
	}
	next, _ = next.Update(tea.KeyMsg{Type: tea.KeyDown})
	next, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next, _ = next.Update(cmd())
	if !config.enabled["javascript"] || config.enabled["go"] ||
		!strings.Contains(next.View(), "JavaScript · activado · ausente") {
		t.Fatalf("unexpected selection: %v\n%s", config.enabled, next.View())
	}
	next, cmd = next.Update(tea.KeyMsg{Type: tea.KeyEnter})
	next, _ = next.Update(cmd())
	if config.enabled["javascript"] {
		t.Fatal("JavaScript remained enabled")
	}
}
