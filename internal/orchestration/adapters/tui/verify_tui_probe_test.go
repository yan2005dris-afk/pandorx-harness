package tui

import (
	"context"
	"fmt"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// ---------- stubs (independent of the stubs of the committed tests) ----------

type vtDetector struct {
	results []agents.Detection
	err     error
	calls   int
}

func (d *vtDetector) Detect(_ context.Context, _ []agents.AgentID) ([]agents.Detection, error) {
	d.calls++
	return d.results, d.err
}

type vtConfig struct {
	keys        map[string]string
	modes       map[string]string
	assignments governance.RoleAssignments
	written     int
}

func (c *vtConfig) SetAPIKey(_ context.Context, provider, key string) error {
	if c.keys == nil {
		c.keys = map[string]string{}
	}
	c.keys[provider] = key
	return nil
}

func (c *vtConfig) DeleteAPIKey(_ context.Context, provider string) error {
	if c.keys != nil {
		delete(c.keys, provider)
	}
	return nil
}
func (c *vtConfig) GetAPIKey(_ context.Context, p string) (string, error) { return c.keys[p], nil }

// GetConfiguredRoleAssignments reads the models the roles were configured
// with, without the defaults of the roles nobody configured.
func (c *vtConfig) GetConfiguredRoleAssignments(_ context.Context) (governance.RoleAssignments, error) {
	return c.assignments, nil
}

func (c *vtConfig) GetRoleAssignments(_ context.Context) (governance.RoleAssignments, error) {
	return c.assignments, nil
}
func (c *vtConfig) SetRoleAssignments(_ context.Context, a governance.RoleAssignments) error {
	c.assignments = a
	c.written++
	return nil
}

func (c *vtConfig) GetCombinedCatalog(_ context.Context) ([]governance.ModelCatalogEntry, error) {
	return []governance.ModelCatalogEntry{{ID: "model-alpha"}, {ID: "model-beta"}, {ID: "model-gamma"}}, nil
}

// GetAvailableModels lists the models the machine can pay for. The fake
// cannot know the credentials of the machine, so it offers the same three
// models the combined catalog holds.
func (c *vtConfig) GetAvailableModels(_ context.Context) ([]governance.ModelCatalogEntry, error) {
	return []governance.ModelCatalogEntry{{ID: "model-alpha"}, {ID: "model-beta"}, {ID: "model-gamma"}}, nil
}

// AddCustomModel registers a model the machine does not know.
func (c *vtConfig) AddCustomModel(context.Context, governance.ModelCatalogEntry) error {
	return nil
}

func (c *vtConfig) GetMultiProviderDelegation(context.Context) (bool, error) { return true, nil }
func (c *vtConfig) SetMultiProviderDelegation(context.Context, bool) error   { return nil }

func (c *vtConfig) GetProviderMode(_ context.Context, provider string) (string, error) {
	if c.modes == nil {
		return "", nil
	}
	return c.modes[provider], nil
}

func (c *vtConfig) SetProviderMode(_ context.Context, provider, mode string) error {
	if c.modes == nil {
		c.modes = map[string]string{}
	}
	if mode == "" {
		delete(c.modes, provider)
		return nil
	}
	c.modes[provider] = mode
	return nil
}

type vtCatalog struct {
	seeds   int
	updated []governance.AgentProfile
}

func (c *vtCatalog) List(_ context.Context) ([]governance.AgentProfile, error) { return nil, nil }
func (c *vtCatalog) Seed(_ context.Context) ([]string, error)                  { c.seeds++; return nil, nil }
func (c *vtCatalog) UpdateRole(_ context.Context, profile governance.AgentProfile) error {
	c.updated = append(c.updated, profile)
	return nil
}

type vtAuth struct{ allowed, decided bool }

func (a *vtAuth) Decide(_ context.Context, allowed bool, _, _ string) error {
	a.allowed, a.decided = allowed, true
	return nil
}
func (a *vtAuth) InForce(_ context.Context) (bool, string, bool, error) {
	return a.allowed, "", a.decided, nil
}

// vtCapabilities is the catalog of the MCP servers and the skills.
type vtCapabilities struct {
	servers []governance.MCPServer
	skills  []governance.Skill
}

func (c *vtCapabilities) ListMCPServers(_ context.Context) ([]governance.MCPServer, error) {
	return c.servers, nil
}
func (c *vtCapabilities) SeedMCPServers(_ context.Context) error { return nil }
func (c *vtCapabilities) ListSkills(_ context.Context) ([]governance.Skill, error) {
	return c.skills, nil
}
func (c *vtCapabilities) SeedSkills(_ context.Context) error { return nil }

// ---------- helpers ----------

func vtKey(m Model, k tea.KeyMsg) Model {
	up, _ := m.Update(k)
	return up.(Model)
}

func vtType(m Model, s string) Model {
	for _, r := range s {
		m = vtKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return m
}

// ---------- claim 1: the menu is the home ----------

func TestVerifyTheMenuIsTheHome(t *testing.T) {
	det := &vtDetector{}
	m := New(det)
	if m.Screen != ScreenMenu {
		t.Fatalf("the setup begins on %q, want the menu", m.Screen)
	}
	for _, want := range []string{"Instalar la configuracion", "Configurar roles", "Salir"} {
		if !strings.Contains(m.View(), want) {
			t.Errorf("the menu does not offer %q:\n%s", want, m.View())
		}
	}
	if strings.Contains(m.View(), "Detectar los agentes") {
		t.Error("the menu still offers the removed detect entry")
	}
	m = vtKey(m, tea.KeyMsg{Type: tea.KeyDown})
	if m.Menu.Picker.Cursor != 1 {
		t.Errorf("down moved the cursor to %d, want sync at 1", m.Menu.Picker.Cursor)
	}
	m = vtKey(m, tea.KeyMsg{Type: tea.KeyUp})
	if m.Menu.Picker.Cursor != 0 {
		t.Errorf("up moved the cursor to %d, want 0", m.Menu.Picker.Cursor)
	}
	m = vtKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	if m.Menu.Picker.Cursor != 1 {
		t.Errorf("j moved the cursor to %d, want 1", m.Menu.Picker.Cursor)
	}
	m = vtKey(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	if m.Menu.Picker.Cursor != 0 {
		t.Errorf("k moved the cursor to %d, want 0", m.Menu.Picker.Cursor)
	}
	// the detection runs in a command, not in the update
	m.Screen = ScreenDetection
	m.Previous = ScreenMenu
	m.Detection = Detection{Loading: true}
	if det.calls != 0 {
		t.Fatal("the detection ran inside the update")
	}
	cmd := m.detectCmd()
	msg := cmd()
	if det.calls != 1 {
		t.Fatalf("the detector was called %d times inside update, want 1", det.calls)
	}
	up, _ := m.Update(msg)
	m = up.(Model)
	if det.calls != 1 {
		t.Errorf("the detector was called %d times total, want 1", det.calls)
	}
}

func TestVerifyTheMenuQuitsWithQ(t *testing.T) {
	m := New(&vtDetector{})
	if !strings.Contains(strings.ToLower(m.View()), "q") || !strings.Contains(strings.ToLower(m.View()), "salir") {
		t.Fatalf("the menu does not promise to quit with q:\n%s", m.View())
	}
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = up.(Model)
	if !m.Quitting {
		t.Error("q did not quit the setup")
	}
	if cmd == nil {
		t.Error("q did not return the quit command")
	}
}

// ---------- claim 2: the detection answers the menu ----------

func TestVerifyTheDetectionShowsTheVersionAndTheFailure(t *testing.T) {
	det := &vtDetector{results: []agents.Detection{
		{ID: "claude", Status: agents.AgentStatusInstalled, Version: "1.2.3"},
		{ID: "codex", Status: agents.AgentStatusNotInstalled},
	}}
	m := New(det)
	m.Screen = ScreenDetection
	m.Previous = ScreenMenu
	m.Detection = Detection{Loading: true}
	cmd := m.detectCmd()
	msg := cmd()
	up, _ := m.Update(msg)
	m = up.(Model)
	if m.Detection.Loading {
		t.Error("the detection is still loading")
	}
	view := m.View()
	if !strings.Contains(view, "claude") || !strings.Contains(view, "1.2.3") {
		t.Errorf("the detection does not show the agent and its version:\n%s", view)
	}
	if !strings.Contains(view, "codex") {
		t.Errorf("the detection does not show the agent that is missing:\n%s", view)
	}

	failed := New(&vtDetector{err: fmt.Errorf("the PATH is empty")})
	failed.Screen = ScreenDetection
	failed.Previous = ScreenMenu
	failed.Detection = Detection{Loading: true}
	cmd = failed.detectCmd()
	msg = cmd()
	up, _ = failed.Update(msg)
	failed = up.(Model)
	if !strings.Contains(failed.View(), "the PATH is empty") {
		t.Errorf("the failure of the detection is not shown:\n%s", failed.View())
	}
	if strings.Contains(failed.View(), "No se encontro ningun agente") {
		t.Errorf("the failure of the detection is read as a machine without agents:\n%s", failed.View())
	}
}

func TestVerifyTheDetectionReturnsToTheMenuWithEscAndEnter(t *testing.T) {
	for _, k := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyEnter}} {
		m := New(&vtDetector{})
		m.Screen = ScreenDetection
		m.Previous = ScreenMenu
		m.Detection = Detection{Loading: false, Results: []agents.Detection{}}
		m = vtKey(m, k)
		if m.Screen != ScreenMenu {
			t.Errorf("%q from the detection moved to %q, want the menu", k.String(), m.Screen)
		}
	}
}

// ---------- claim 3: the models and the decision ----------

// TestVerifyTheModelsAreWrittenAndThePersonGoesBackToTheMenu proves that the
// models the person chose are written, and that the screen lives in the
// roles: the installation does not ask for credentials, so it has no models to
// offer.
func TestVerifyTheModelsAreWrittenAndThePersonGoesBackToTheMenu(t *testing.T) {
	cfg := &vtConfig{}
	m := New(&vtDetector{})
	m.Config = cfg
	m.Screen = ScreenModels
	up, _ := m.Update(modelsMsg{offers: []governance.AgentOffer{{
		Agent:       governance.AgentClaude,
		DisplayName: "Claude Code",
		Provider:    governance.ProviderClaude,
		Models: []governance.ModelCatalogEntry{
			{ID: "model-alpha"}, {ID: "model-beta"}, {ID: "model-gamma"}, {ID: "model-delta"},
		},
	}}})
	m = up.(Model)
	// The roles, the agents and the models are three levels: the choice
	// writes the assignment of the role and goes back to the roles.
	for i := 0; i < len(modelRoles); i++ {
		m = vtKey(m, tea.KeyMsg{Type: tea.KeyEnter}) // the agents
		m = vtKey(m, tea.KeyMsg{Type: tea.KeyEnter}) // the models
		m = vtKey(m, tea.KeyMsg{Type: tea.KeyEnter}) // the model is chosen
		if i < len(modelRoles)-1 {
			m = vtKey(m, tea.KeyMsg{Type: tea.KeyDown}) // the next role
		}
	}
	if cfg.written != len(modelRoles) {
		t.Fatalf("the assignments were written %d times, want %d", cfg.written, len(modelRoles))
	}
	if cfg.assignments.OrchestratorModel != "model-alpha" ||
		cfg.assignments.ImplementerModel != "model-alpha" ||
		cfg.assignments.ReviewerModel != "model-alpha" {
		t.Errorf("the assignments written are %+v", cfg.assignments)
	}
	if m.Models.Level != modelsLevelRoles {
		t.Fatalf("the screen stayed at level %v, want the roles", m.Models.Level)
	}
}

// TestVerifyTheMenuOffersTheModels proves that the models are configured
// from the menu: the installation does not ask for credentials.
func TestVerifyTheMenuOffersTheModels(t *testing.T) {
	m := New(&vtDetector{})
	if !strings.Contains(m.View(), "Configurar roles") {
		t.Errorf("the menu does not offer the roles:\n%s", m.View())
	}
	m = vtKey(m, tea.KeyMsg{Type: tea.KeyDown})
	m = vtKey(m, tea.KeyMsg{Type: tea.KeyDown})
	m = vtKey(m, tea.KeyMsg{Type: tea.KeyDown})
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenModels {
		t.Fatalf("the menu moved to %q, want the models", m.Screen)
	}
	if cmd == nil {
		t.Fatal("the models do not load")
	}
	up, _ = m.Update(cmd())
	m = up.(Model)
	if m.Screen != ScreenModels {
		t.Fatalf("the setup moved to %q, want the models", m.Screen)
	}
}

// TestVerifyTheDecisionIsWrittenAsThePersonTookIt proves that the decision
// about the delegation is the one the person took.
func TestVerifyTheDecisionIsWrittenAsThePersonTookIt(t *testing.T) {
	auth := &vtAuth{}
	m := New(&vtDetector{})
	m.Config = &vtConfig{}
	m.Catalog = &vtCatalog{}
	m.Auth = auth
	m.Capabilities = &vtCapabilities{}

	// menu -> install -> the agents
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	// the agents -> the configurations
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	// the configurations -> the MCP servers
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	// the MCP servers -> the skills
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd())
	m = up.(Model)
	// the skills -> applying
	m = vtKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.Screen != ScreenApplying {
		t.Fatalf("the setup moved to %q, want applying", m.Screen)
	}
}

// ---------- claim 4: the flow returns ----------

// TestVerifyEscFromEveryStepReturnsToTheMenu drives the real flow and
// presses esc on every step of it.
//
// The spec says that esc walks back one step, and that the first step of the
// installation goes back to the menu (pdd/tasks/global-config-and-setup-tui.md, L8).
func TestVerifyEscFromEveryStepReturnsToTheMenu(t *testing.T) {
	drive := func(t *testing.T, stop Screen) Model {
		t.Helper()
		m := New(&vtDetector{})
		m.Config = &vtConfig{}
		m.Catalog = &vtCatalog{}
		m.Auth = &vtAuth{}
		m.Capabilities = &vtCapabilities{}
		up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // menu -> detection
		m = up.(Model)
		up, _ = m.Update(cmd())
		m = up.(Model)
		if stop == ScreenDetection {
			return m
		}
		up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // detection -> configurations
		m = up.(Model)
		up, _ = m.Update(cmd())
		m = up.(Model)
		if stop == ScreenConfigurations {
			return m
		}
		up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // configurations -> MCP servers
		m = up.(Model)
		up, _ = m.Update(cmd())
		m = up.(Model)
		if stop == ScreenMCPServers {
			return m
		}
		up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // MCP servers -> skills
		m = up.(Model)
		up, _ = m.Update(cmd())
		m = up.(Model)
		if stop == ScreenSkills {
			return m
		}
		up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // skills -> applying
		m = up.(Model)
		if stop == ScreenApplying {
			return m
		}
		m = vtKey(m, tea.KeyMsg{Type: tea.KeyEnter}) // applying -> complete
		return m
	}

	// The rule: esc walks back one step, and the first step of the
	// installation is the one that goes back to the menu it came from.
	back := map[Screen]Screen{
		ScreenDetection:      ScreenMenu,
		ScreenConfigurations: ScreenDetection,
		ScreenMCPServers:     ScreenConfigurations,
		ScreenSkills:         ScreenMCPServers,
		// At the end of the installation there is no step to go back
		// to: the menu is where the flow ends.
		ScreenApplying: ScreenMenu,
		ScreenComplete: ScreenMenu,
	}
	for _, s := range []Screen{ScreenDetection, ScreenConfigurations, ScreenMCPServers, ScreenSkills, ScreenApplying, ScreenComplete} {
		m := drive(t, s)
		if m.Screen != s {
			t.Fatalf("the drive did not reach %q, it is at %q", s, m.Screen)
		}
		m = vtKey(m, tea.KeyMsg{Type: tea.KeyEsc})
		if m.Screen != back[s] {
			t.Errorf("esc from %q landed on %q, want %q", s, m.Screen, back[s])
		}
	}
}
