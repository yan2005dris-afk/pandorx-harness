package main

import (
	"context"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
)

// TestProbeTheChosenLevelLandsInTheProfileOfTheMachine proves the write
// path of the level in the real composition: what the person chose lands in
// the profile of the role, in the catalog of the machine, and the roles the
// person did not touch are as they were.
func TestProbeTheChosenLevelLandsInTheProfileOfTheMachine(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	m, closeFn, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}
	defer closeFn()

	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // menu -> detection
	m = up.(tui.Model)
	up, _ = m.Update(cmd())
	m = up.(tui.Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // detection -> configurations
	m = up.(tui.Model)
	up, _ = m.Update(cmd()) // the roles arrive
	m = up.(tui.Model)
	if m.Screen != tui.ScreenConfigurations {
		t.Fatalf("the installation is at %q", m.Screen)
	}
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown}) // the orchestrator explains more
	m = up.(tui.Model)
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)

	profiles, err := orchsqlite.NewGlobalCatalogReader(home).ListAgentProfiles(context.Background())
	if err != nil {
		t.Fatalf("the roles of the machine: %v", err)
	}
	byID := map[string]governance.AgentProfile{}
	for _, p := range profiles {
		byID[p.ID] = p
	}
	if byID["orchestrator"].Explanation != governance.ExplanationDetailed {
		t.Errorf("the level of the orchestrator is %q", byID["orchestrator"].Explanation)
	}
	if byID["orchestrator"].Audience != governance.AudiencePerson {
		t.Errorf("the audience of the orchestrator is %q", byID["orchestrator"].Audience)
	}
	if byID["implementer"].Explanation != governance.ExplanationDetailed {
		t.Errorf("the level of the implementer is %q", byID["implementer"].Explanation)
	}
	if byID["implementer"].Audience != governance.AudienceAgent {
		t.Errorf("the audience of the implementer is %q", byID["implementer"].Audience)
	}
}
