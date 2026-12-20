package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTheNavigationStackPopsTwiceCleanly(t *testing.T) {
	// Start at menu
	m := New(&pDetector{})
	m.Screen = ScreenMenu

	// 1. Enter Detection from Menu
	m = m.navigateTo(ScreenDetection)
	if m.Screen != ScreenDetection {
		t.Fatalf("expected screen %s, got %s", ScreenDetection, m.Screen)
	}

	// 2. Enter Configurations from Detection
	m = m.navigateTo(ScreenConfigurations)
	if m.Screen != ScreenConfigurations {
		t.Fatalf("expected screen %s, got %s", ScreenConfigurations, m.Screen)
	}

	// First Esc: should return from Configurations to Detection
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Screen != ScreenDetection {
		t.Fatalf("first Esc: expected screen %s, got %s", ScreenDetection, m.Screen)
	}

	// Second Esc: should return from Detection to Menu (NOT getting stuck at Detection!)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Screen != ScreenMenu {
		t.Fatalf("second Esc: expected screen %s, got %s", ScreenMenu, m.Screen)
	}
}

func TestTheNavigationPreservesUpperLevelCursorOnEsc(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenModels
	m.Models.Level = modelsLevelAgents
	m.Models.Role = 2  // implementer
	m.Models.Agent = 1 // second agent

	// Move into models level
	m.Models.Level = modelsLevelModels
	m.Models.Model = 3

	// Esc from models level back to agents level
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Models.Level != modelsLevelAgents {
		t.Fatalf("expected level %d, got %d", modelsLevelAgents, m.Models.Level)
	}
	if m.Models.Agent != 1 {
		t.Fatalf("expected agent cursor 1, got %d", m.Models.Agent)
	}
	if m.Models.Role != 2 {
		t.Fatalf("expected role cursor 2, got %d", m.Models.Role)
	}

	// Esc from agents level back to roles level
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Models.Level != modelsLevelRoles {
		t.Fatalf("expected level %d, got %d", modelsLevelRoles, m.Models.Level)
	}
	if m.Models.Role != 2 {
		t.Fatalf("expected role cursor 2, got %d", m.Models.Role)
	}
}
