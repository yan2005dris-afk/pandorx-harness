package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSkillsMenuHasNoMCPManagementRoute(t *testing.T) {
	m := New(nil)
	m.Menu.Picker.Cursor = menuSkillsManage
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.Screen != ScreenSkillsManage {
		t.Fatalf("screen=%q, want skills manager", m.Screen)
	}
	for i, option := range m.SkillsManage.Picker.Options {
		if strings.Contains(option, "MCP") {
			t.Fatalf("skills option %d exposes MCP management: %q", i, option)
		}
		m.SkillsManage.Picker.Cursor = i
		next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = next.(Model)
		if m.Screen == ScreenMCPAgents {
			t.Fatalf("skills option %d opens MCP assignment", i)
		}
		m.Screen = ScreenSkillsManage
	}
}
