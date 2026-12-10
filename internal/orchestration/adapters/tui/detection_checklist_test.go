package tui

import (
	"context"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// TestTheDetectionScreenShowsMiniMaxCodeAsAnAgentToInstallInto pins that the
// installer offers MiniMax Code with the same semantics as the other agents:
// it is listed with its version, it can be chosen when it is installed, and
// it cannot be chosen when it is not.
func TestTheDetectionScreenShowsMiniMaxCodeAsAnAgentToInstallInto(t *testing.T) {
	m := New(&stubDetector{})
	m.Screen = ScreenDetection
	m.Detection = Detection{Installing: true, Results: []agents.Detection{
		{ID: "mcode", Status: agents.AgentStatusInstalled, Version: "0.6.13"},
		{ID: "absent", Status: agents.AgentStatusNotInstalled},
	}}

	view := m.View()
	if !strings.Contains(view, "mcode") {
		t.Fatalf("the screen does not show MiniMax Code:\n%s", view)
	}
	if !strings.Contains(view, "0.6.13") {
		t.Fatalf("the screen does not show the version of MiniMax Code:\n%s", view)
	}
	if !strings.Contains(view, "no instalado") {
		t.Fatalf("the screen does not mark the agent that is not installed:\n%s", view)
	}

	// The installed agent can be chosen.
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = updated.(Model)
	if !m.Detection.Selected["mcode"] {
		t.Fatalf("MiniMax Code was not chosen: %v", m.Detection.Selected)
	}

	// The one that is not installed cannot: there is no home to write the
	// configuration into.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = updated.(Model)
	if m.Detection.Selected["absent"] {
		t.Fatalf("an agent that is not installed was chosen: %v", m.Detection.Selected)
	}
}

// The detection is a checklist: the person chooses the agents the
// configuration is installed into, and the ones they did not choose are
// left alone.
func TestTheDetectionIsAChecklistOfTheAgentsToInstallInto(t *testing.T) {
	m := New(&stubDetector{})
	m.Screen = ScreenDetection
	m.Detection = Detection{Installing: true, Results: []agents.Detection{
		{ID: "claude", Status: agents.AgentStatusInstalled, Version: "2.1.238"},
		{ID: "codex", Status: agents.AgentStatusInstalled, Version: "0.163.0"},
	}}

	// space chooses the agent under the cursor.
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = updated.(Model)
	if !m.Detection.Selected["claude"] {
		t.Fatalf("the agent under the cursor was not chosen: %v", m.Detection.Selected)
	}

	// the screen says which ones are chosen.
	view := m.View()
	if !strings.Contains(view, "[x] claude") {
		t.Fatalf("the screen does not show the chosen agent:\n%s", view)
	}
	if !strings.Contains(view, "[ ] codex") {
		t.Fatalf("the screen does not show the agent that was left alone:\n%s", view)
	}

	// the cursor walks the list, and space chooses the next one.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	m = updated.(Model)
	if !m.Detection.Selected["codex"] {
		t.Fatalf("the second agent was not chosen: %v", m.Detection.Selected)
	}
	if !m.Detection.Selected["claude"] {
		t.Fatalf("the first agent was unchosen: %v", m.Detection.Selected)
	}
}

// stubManifest records the choice of the person, as the setup does.
type stubManifest struct {
	targets agents.ManifestTargets
	err     error
}

func (s *stubManifest) SaveTargets(_ context.Context, targets agents.ManifestTargets) error {
	s.targets = targets
	return s.err
}

// TestTheSetupRecordsTheChoiceOfThePerson pins that the choice survives the
// closing of the setup: the agents she marked, the roles of the catalog and
// the skills she chose are written down before the setup says it finished.
//
// A choice that lives only in the memory of the setup is a choice that dies
// with it.
func TestTheSetupRecordsTheChoiceOfThePerson(t *testing.T) {
	manifest := &stubManifest{}
	m := New(nil)
	m.Manifest = manifest
	m.Screen = ScreenSkills
	m.Detection = Detection{Selected: map[agents.AgentID]bool{
		agents.AgentMCode:  true,
		agents.AgentClaude: true,
		agents.AgentCodex:  false,
	}}
	m.Skills = Skills{Loaded: true, Checklist: Checklist{
		IDs:      []string{"rtk", "impeccable"},
		Selected: map[string]bool{"rtk": true, "impeccable": false},
	}}
	m.Configurations = Configurations{Roles: []governance.AgentProfile{
		{ID: "implementer", Version: "1.0.0"},
	}}

	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenApplying {
		t.Fatalf("the screen is %q, want the applying one", m.Screen)
	}

	targets := manifest.targets
	if len(targets.Agents) != 2 {
		t.Fatalf("the agents recorded are %v, want the two the person marked", targets.Agents)
	}
	if targets.Agents[0] != agents.AgentClaude || targets.Agents[1] != agents.AgentMCode {
		t.Errorf("the agents recorded are %v, want them sorted", targets.Agents)
	}
	if len(targets.Skills) != 1 || targets.Skills[0] != "rtk" {
		t.Errorf("the skills recorded are %v, want [rtk]", targets.Skills)
	}
	if len(targets.Roles) != 1 || targets.Roles[0] != "implementer" {
		t.Errorf("the roles recorded are %v, want [implementer]", targets.Roles)
	}
}
