package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
)

// NavigationConfigurator persists and checks workspace navigation settings.
type NavigationConfigurator interface {
	NavigationSettings() (map[string]bool, error)
	SetNavigationLanguage(language string, enabled bool) error
	LanguageServerAvailable(language string) bool
}

var navigationLanguages = []struct{ id, label string }{
	{"go", "Go"}, {"javascript", "JavaScript"}, {"typescript", "TypeScript"},
	{"php", "PHP"}, {"java", "Java"},
}

type NavigationScreen struct {
	picker  Picker
	enabled map[string]bool
	busy    bool
	err     error
}

type navigationSettingsMsg struct {
	screen NavigationScreen
}

func (m Model) loadNavigationCmd(cursor int, language string, enabled bool) tea.Cmd {
	config := m.NavigationConfig
	return func() tea.Msg {
		screen := NavigationScreen{picker: Picker{Cursor: max(cursor, 0)}}
		if config == nil {
			screen.err = fmt.Errorf("Configuración del proyecto no disponible")
			return navigationSettingsMsg{screen}
		}
		if language != "" {
			screen.err = config.SetNavigationLanguage(language, enabled)
		}
		var err error
		screen.enabled, err = config.NavigationSettings()
		if screen.err == nil {
			screen.err = err
		}
		if err != nil {
			return navigationSettingsMsg{screen}
		}
		for _, lang := range navigationLanguages {
			state := "desactivado"
			if screen.enabled[lang.id] {
				state = "activado"
			}
			availability := "disponible"
			if !config.LanguageServerAvailable(lang.id) {
				availability = "ausente"
			}
			screen.picker.Options = append(screen.picker.Options, fmt.Sprintf("%s · %s · %s", lang.label, state, availability))
		}
		return navigationSettingsMsg{screen}
	}
}

func (m Model) updateNavigation(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case navigationSettingsMsg:
		m.Navigation = msg.screen
	case tea.KeyMsg:
		if m.Navigation.busy {
			return m, nil
		}
		switch msg.String() {
		case "esc":
			m.popScreen()
		case "up", "k":
			m.Navigation.picker.Move(-1)
		case "down", "j":
			m.Navigation.picker.Move(1)
		case "enter", " ":
			if len(m.Navigation.picker.Options) == 0 {
				return m, nil
			}
			cursor := m.Navigation.picker.Cursor
			language := navigationLanguages[cursor].id
			m.Navigation.busy = true
			return m, m.loadNavigationCmd(cursor, language, !m.Navigation.enabled[language])
		}
	}
	return m, nil
}

func (m Model) viewNavigation() string {
	screen := m.Navigation
	content := screen.picker.View()
	if screen.busy {
		content = "Consultando configuración del proyecto…"
	}
	if screen.err != nil {
		content = join(content, errorText(screen.err.Error()))
	}
	return join(title("Navegación de código (LSP)"), "", content, "", hint("↑/↓  elegir   Enter/Espacio  cambiar   Esc  volver"))
}
