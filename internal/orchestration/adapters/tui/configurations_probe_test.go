package tui

import (
	"context"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// cpCatalog is the catalog of the screen of the configurations, as the
// verification drives it.
type cpCatalog struct {
	roles   []governance.AgentProfile
	updated []governance.AgentProfile
}

func (c *cpCatalog) List(_ context.Context) ([]governance.AgentProfile, error) { return c.roles, nil }
func (c *cpCatalog) Seed(_ context.Context) ([]string, error)                  { return nil, nil }
func (c *cpCatalog) UpdateRole(_ context.Context, p governance.AgentProfile) error {
	c.updated = append(c.updated, p)
	return nil
}

// cpCapabilities is the catalog of the MCP servers and the skills, as the
// verification drives it.
type cpCapabilities struct {
	servers []governance.MCPServer
	skills  []governance.Skill
}

func (c *cpCapabilities) ListMCPServers(_ context.Context) ([]governance.MCPServer, error) {
	return c.servers, nil
}
func (c *cpCapabilities) SeedMCPServers(_ context.Context) error { return nil }
func (c *cpCapabilities) ListSkills(_ context.Context) ([]governance.Skill, error) {
	return c.skills, nil
}
func (c *cpCapabilities) SeedSkills(_ context.Context) error { return nil }

// cpDetector is the detector of the machine.
type cpDetector struct{}

func (d *cpDetector) Detect(_ context.Context, _ []agents.AgentID) ([]agents.Detection, error) {
	return []agents.Detection{
		{ID: "claude", Version: "1.0", Status: agents.AgentStatusInstalled},
	}, nil
}

// cpRoles are the roles of the machine.
func cpRoles() []governance.AgentProfile {
	return []governance.AgentProfile{
		{
			ID:          "orchestrator",
			Version:     "1.0.0",
			Description: "Plans the work.",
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
		{
			ID:          "reviewer",
			Version:     "1.0.0",
			Description: "Reviews the work.",
			Explanation: governance.ExplanationDetailed,
			Audience:    governance.AudienceAgent,
		},
	}
}

// cpKey presses a key on the setup.
func cpKey(m Model, k tea.KeyMsg) Model {
	up, _ := m.Update(k)
	return up.(Model)
}

// cpDrive walks the installation up to the screen of the configurations.
func cpDrive(t *testing.T) (Model, *cpCatalog) {
	t.Helper()
	catalog := &cpCatalog{roles: cpRoles()}
	m := New(&cpDetector{})
	m.Catalog, m.Config, m.Auth = catalog, &stubConfig{}, &stubAuth{}
	m.Capabilities = &cpCapabilities{}
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // menu -> detection
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // detection -> configurations
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	if m.Screen != ScreenConfigurations {
		t.Fatalf("the flow is at %q, want the configurations", m.Screen)
	}
	return m, catalog
}

// TestProbeTheConfigurationsAreAStepOfTheInstallation pins the place of the
// screen in the flow: after the agents and before the tools the agents get.
func TestProbeTheConfigurationsAreAStepOfTheInstallation(t *testing.T) {
	m, _ := cpDrive(t)
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenMCPServers {
		t.Fatalf("the flow is at %q, want the MCP servers", m.Screen)
	}
}

// TestProbeTheConfigurationsShowTheRolesTheirAudienceAndTheirLevel pins what
// the screen tells the person.
func TestProbeTheConfigurationsShowTheRolesTheirAudienceAndTheirLevel(t *testing.T) {
	m, _ := cpDrive(t)
	view := m.View()
	for _, want := range []string{"orchestrator", "implementer", "reviewer",
		"Plans the work.", "Writes the code.", "Reviews the work.",
		"habla con la persona", "reporta al orquestador",
		"el porque", "con contexto", "detallado"} {
		if !strings.Contains(view, want) {
			t.Errorf("the screen does not show %q:\n%s", want, view)
		}
	}
}

// TestProbeTheRadioMovesWithUpDownAndJK pins the keys of the radio.
func TestProbeTheRadioMovesWithUpDownAndJK(t *testing.T) {
	m, _ := cpDrive(t)
	m = cpKey(m, tea.KeyMsg{Type: tea.KeyDown})
	if got := m.Configurations.Choice; got != governance.ExplanationDetailed {
		t.Fatalf("after down the choice is %q", got)
	}
	m = cpKey(m, tea.KeyMsg{Type: tea.KeyUp})
	if got := m.Configurations.Choice; got != governance.ExplanationContext {
		t.Fatalf("after up the choice is %q", got)
	}
	m = cpKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if got := m.Configurations.Choice; got != governance.ExplanationDetailed {
		t.Fatalf("after j the choice is %q", got)
	}
	m = cpKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	if got := m.Configurations.Choice; got != governance.ExplanationContext {
		t.Fatalf("after k the choice is %q", got)
	}
}

// TestProbeTheFloorOfTheScaleIsStillAnExplanation pins the bottom of the
// scale: the reason of a decision, never silence.
func TestProbeTheFloorOfTheScaleIsStillAnExplanation(t *testing.T) {
	m, _ := cpDrive(t)
	for i := 0; i < 8; i++ {
		m = cpKey(m, tea.KeyMsg{Type: tea.KeyUp})
	}
	if got := m.Configurations.Choice; got != governance.ExplanationWhy {
		t.Fatalf("the floor of the scale is %q", got)
	}
	if !strings.Contains(m.View(), "el porque") {
		t.Errorf("the floor of the scale is not an explanation:\n%s", m.View())
	}
}

// TestProbeTheChosenLevelIsWrittenAndTheOthersAreNot pins that the catalog
// receives the role that talks to the person, and only that one: the roles
// that report to the orchestrator are not the person's to configure.
func TestProbeTheChosenLevelIsWrittenAndTheOthersAreNot(t *testing.T) {
	m, catalog := cpDrive(t)
	m = cpKey(m, tea.KeyMsg{Type: tea.KeyDown})
	m = cpKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(catalog.updated) != 1 {
		t.Fatalf("the catalog received %d roles, want 1", len(catalog.updated))
	}
	if catalog.updated[0].ID != "orchestrator" ||
		catalog.updated[0].Explanation != governance.ExplanationDetailed {
		t.Errorf("the role written is %+v", catalog.updated[0])
	}
}

// TestProbeTheLevelsThatWereNotChosenAreNotWritten pins that the catalog
// stays quiet when the person chose nothing.
func TestProbeTheLevelsThatWereNotChosenAreNotWritten(t *testing.T) {
	m, catalog := cpDrive(t)
	m = cpKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if len(catalog.updated) != 0 {
		t.Fatalf("the catalog received %d roles, want none", len(catalog.updated))
	}
}
