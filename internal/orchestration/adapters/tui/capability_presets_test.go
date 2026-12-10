package tui

import (
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestCapabilityPresetAppliesAcrossChecklistsAndKeepsManualEdits(t *testing.T) {
	m := New(nil)
	m.Screen = ScreenMCPServers
	servers := []governance.MCPServer{{ID: "dbhub"}, {ID: "engram"}, {ID: "docs-server"}}
	skills := []governance.Skill{{ID: "rtk"}, {ID: "impeccable"}}
	next, _ := m.Update(mcpServersMsg{servers: servers})
	m = next.(Model)
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	if got := m.SelectedMCPServers(); len(got) != 0 {
		t.Fatalf("minimal visible server = %v, want empty", got)
	}
	m.Screen = ScreenSkills
	next, _ = m.Update(skillsMsg{skills: skills})
	m = next.(Model)
	if got := m.SelectedSkills(); !slices.Equal(got, []string{"rtk"}) {
		t.Fatalf("loaded skills = %v", got)
	}
	m = capKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("5")})
	if got := m.SelectedMCPServers(); !slices.Equal(got, []string{"dbhub", "engram", "docs-server"}) || len(m.SelectedSkills()) != len(skills) {
		t.Fatalf("full exposed legacy MCP servers or missed skills: servers=%v skills=%v", got, m.SelectedSkills())
	}
	m = capKey(m, tea.KeyMsg{Type: tea.KeySpace})
	next, _ = m.Update(skillsMsg{skills: skills})
	m = next.(Model)
	if got := m.SelectedSkills(); len(got) != 1 {
		t.Fatalf("a refreshed checklist erased the manual toggle: %v", got)
	}
}
