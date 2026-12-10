package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// stubLevels is the catalog of the screen of the configurations: it holds
// the roles and remembers the ones the person changed.
type stubLevels struct {
	roles   []governance.AgentProfile
	updated []governance.AgentProfile
}

func (c *stubLevels) List(_ context.Context) ([]governance.AgentProfile, error) {
	return c.roles, nil
}

func (c *stubLevels) Seed(_ context.Context) ([]string, error) { return nil, nil }

func (c *stubLevels) UpdateRole(_ context.Context, profile governance.AgentProfile) error {
	c.updated = append(c.updated, profile)
	return nil
}

// levelRoles are the roles the screen shows: one that answers to the person
// and one that reports to the orchestrator.
func levelRoles() []governance.AgentProfile {
	return []governance.AgentProfile{
		{
			ID:          "orchestrator",
			Version:     "1.0.0",
			Description: "Plans the work and delegates it.",
			Explanation: governance.ExplanationContext,
			Audience:    governance.AudiencePerson,
		},
		{
			ID:          "implementer",
			Version:     "1.0.0",
			Description: "Writes the code.",
			Explanation: governance.ExplanationDetailed,
			Audience:    governance.AudienceAgent,
		},
	}
}

// levelScreen builds the setup with the screen of the configurations loaded.
func levelScreen(t *testing.T, catalog *stubLevels) Model {
	t.Helper()
	m := New(nil)
	m.Catalog = catalog
	m.Screen = ScreenConfigurations
	m.Previous = ScreenDetection
	up, _ := m.Update(configurationsMsg{roles: catalog.roles})
	return up.(Model)
}

// levelKey presses a key on the setup.
func levelKey(m Model, k tea.KeyMsg) Model {
	up, _ := m.Update(k)
	return up.(Model)
}

// TestTheConfigurationsScreenShowsTheRolesAndWhoTheyExplainTo pins what the
// screen is for: the person sees the roles that are going to be installed,
// who each one talks to, and the levels they can choose from.
func TestTheConfigurationsScreenShowsTheRolesAndWhoTheyExplainTo(t *testing.T) {
	m := levelScreen(t, &stubLevels{roles: levelRoles()})
	view := m.View()
	for _, want := range []string{
		"orchestrator", "implementer",
		"habla con la persona", "reporta al orquestador",
		"el porque", "con contexto", "detallado",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen does not show %q:\n%s", want, view)
		}
	}
}

// TestTheRadioStartsOnTheLevelThePersonAlreadyHas pins the radio: it opens
// where the machine was, so running the setup again does not change what the
// person chose.
func TestTheRadioStartsOnTheLevelThePersonAlreadyHas(t *testing.T) {
	m := levelScreen(t, &stubLevels{roles: levelRoles()})
	if m.Configurations.Choice != governance.ExplanationContext {
		t.Fatalf("the radio is on %q, want %q", m.Configurations.Choice, governance.ExplanationContext)
	}
}

// TestTheRadioMovesAlongTheScale pins the keys of the radio, and the floor:
// the reason of a decision, never silence.
func TestTheRadioMovesAlongTheScale(t *testing.T) {
	m := levelScreen(t, &stubLevels{roles: levelRoles()})

	m = levelKey(m, tea.KeyMsg{Type: tea.KeyDown})
	if got := m.Configurations.Choice; got != governance.ExplanationDetailed {
		t.Errorf("the choice is %q, want %q", got, governance.ExplanationDetailed)
	}
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyUp})
	if got := m.Configurations.Choice; got != governance.ExplanationContext {
		t.Errorf("the choice is %q, want %q", got, governance.ExplanationContext)
	}
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyUp})
	if got := m.Configurations.Choice; got != governance.ExplanationWhy {
		t.Errorf("the choice is %q, want %q", got, governance.ExplanationWhy)
	}
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyUp})
	if got := m.Configurations.Choice; got != governance.ExplanationWhy {
		t.Errorf("the choice went under the floor: %q", got)
	}
}

// TestTheChosenLevelIsWrittenInTheProfileOfTheRoleThatTalksToThePerson
// pins where the choice lands: the profile of the role that answers to the
// person. The roles that report to the orchestrator are not the person's to
// configure.
func TestTheChosenLevelIsWrittenInTheProfileOfTheRoleThatTalksToThePerson(t *testing.T) {
	catalog := &stubLevels{roles: levelRoles()}
	m := levelScreen(t, catalog)
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyDown})
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyEnter})

	if len(catalog.updated) != 1 {
		t.Fatalf("the catalog received %d roles, want 1", len(catalog.updated))
	}
	written := catalog.updated[0]
	if written.ID != "orchestrator" {
		t.Errorf("the role written is %q, want the orchestrator", written.ID)
	}
	if written.Explanation != governance.ExplanationDetailed {
		t.Errorf("the level written is %q, want %q", written.Explanation, governance.ExplanationDetailed)
	}
}

// TestTheRolesThatReportToTheOrchestratorAreNotThePersonsToConfigure pins
// that the level of a role that reports to the orchestrator is not the
// person's to change: a report is always complete.
func TestTheRolesThatReportToTheOrchestratorAreNotThePersonsToConfigure(t *testing.T) {
	catalog := &stubLevels{roles: levelRoles()}
	m := levelScreen(t, catalog)
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyUp}) // the reason, and nothing else
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyEnter})

	for _, written := range catalog.updated {
		if written.ID != "orchestrator" {
			t.Errorf("the role %q was written, and it is not the one that talks to the person", written.ID)
		}
	}
}

// TestTheLevelsThatWereNotChosenAreNotWritten keeps the catalog quiet: a
// choice that is the one the role already had is not written.
func TestTheLevelsThatWereNotChosenAreNotWritten(t *testing.T) {
	catalog := &stubLevels{roles: levelRoles()}
	m := levelScreen(t, catalog)
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(catalog.updated) != 0 {
		t.Errorf("the catalog received %d roles, want none", len(catalog.updated))
	}
}

// TestTheInstallationContinuesToTheMCPServers pins where the screen sits in
// the installation: the configurations come before the tools the agents get.
// The models are not here: the installation does not ask for credentials.
func TestTheInstallationContinuesToTheMCPServers(t *testing.T) {
	m := levelScreen(t, &stubLevels{roles: levelRoles()})
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Screen != ScreenMCPServers {
		t.Errorf("the setup moved to %q, want the MCP servers", m.Screen)
	}
}

// TestEscFromTheConfigurationsGoesBackToTheDetection pins the way back.
func TestEscFromTheConfigurationsGoesBackToTheDetection(t *testing.T) {
	m := levelScreen(t, &stubLevels{roles: levelRoles()})
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.Screen != ScreenDetection {
		t.Errorf("esc landed on %q, want the detection", m.Screen)
	}
}

// TestTheDetectionContinuesToTheConfigurations pins the step that comes
// after the agents: the configurations that are going to be installed.
func TestTheDetectionContinuesToTheConfigurations(t *testing.T) {
	m := New(nil)
	m.Screen = ScreenDetection
	m.Previous = ScreenMenu
	m.Detection = Detection{Installing: true}
	m = levelKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Screen != ScreenConfigurations {
		t.Fatalf("the detection moved to %q, want the configurations", m.Screen)
	}
}

// TestTheRolesAreShownInTheOrderTheyRunIn pins the order of the roles: the
// catalog hands them in the order it stores them, and the screen shows them
// in the order the flow runs them.
func TestTheRolesAreShownInTheOrderTheyRunIn(t *testing.T) {
	catalog := &stubLevels{roles: []governance.AgentProfile{
		{ID: "reviewer", Version: "1.0.0"},
		{ID: "implementer", Version: "1.0.0"},
		{ID: "orchestrator", Version: "1.0.0"},
	}}
	m := levelScreen(t, catalog)
	for i, want := range []string{"orchestrator", "implementer", "reviewer"} {
		if m.Configurations.Roles[i].ID != want {
			t.Errorf("the role %d is %q, want %q", i, m.Configurations.Roles[i].ID, want)
		}
	}
}
