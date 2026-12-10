package tui

import (
	"context"
	"errors"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// stubDetector reports the agents the test wants.
type stubDetector struct {
	results []agents.Detection
	err     error
	calls   int
}

func (d *stubDetector) Detect(_ context.Context, _ []agents.AgentID) ([]agents.Detection, error) {
	d.calls++
	return d.results, d.err
}

// stubConfig records what the setup wrote.
type stubConfig struct {
	keys             map[string]string
	modes            map[string]string
	catalog          []governance.ModelCatalogEntry
	multiProvider    bool
	multiProviderSet bool
	assignments      governance.RoleAssignments
	written          bool
}

func (c *stubConfig) SetAPIKey(_ context.Context, provider, key string) error {
	if c.keys == nil {
		c.keys = map[string]string{}
	}
	c.keys[provider] = key
	return nil
}

func (c *stubConfig) DeleteAPIKey(_ context.Context, provider string) error {
	if c.keys != nil {
		delete(c.keys, provider)
	}
	return nil
}

func (c *stubConfig) GetAPIKey(_ context.Context, provider string) (string, error) {
	return c.keys[provider], nil
}

func (c *stubConfig) GetRoleAssignments(_ context.Context) (governance.RoleAssignments, error) {
	return c.assignments, nil
}

// GetConfiguredRoleAssignments reads the models the roles were configured
// with, without the defaults of the roles nobody configured.
func (c *stubConfig) GetConfiguredRoleAssignments(_ context.Context) (governance.RoleAssignments, error) {
	return c.assignments, nil
}

func (c *stubConfig) SetRoleAssignments(_ context.Context, a governance.RoleAssignments) error {
	c.assignments = a
	c.written = true
	return nil
}

// GetAvailableModels lists the models the machine can use.
func (c *stubConfig) GetAvailableModels(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	return c.GetCombinedCatalog(ctx)
}

// AddCustomModel registers a model the machine does not know.
func (c *stubConfig) AddCustomModel(context.Context, governance.ModelCatalogEntry) error {
	return nil
}

func (c *stubConfig) GetCombinedCatalog(_ context.Context) ([]governance.ModelCatalogEntry, error) {
	if c.catalog != nil {
		return c.catalog, nil
	}
	return []governance.ModelCatalogEntry{
		{ID: "model-a", Provider: governance.ProviderGemini},
		{ID: "model-b", Provider: governance.ProviderClaude},
	}, nil
}

func (c *stubConfig) GetProviderMode(_ context.Context, provider string) (string, error) {
	if c.modes == nil {
		return "", nil
	}
	return c.modes[provider], nil
}

func (c *stubConfig) SetProviderMode(_ context.Context, provider, mode string) error {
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

func (c *stubConfig) GetMultiProviderDelegation(context.Context) (bool, error) {
	if !c.multiProviderSet {
		return true, nil
	}
	return c.multiProvider, nil
}

func (c *stubConfig) SetMultiProviderDelegation(_ context.Context, enabled bool) error {
	c.multiProvider, c.multiProviderSet = enabled, true
	return nil
}

// stubAuth records the decision about the delegation.
type stubAuth struct {
	allowed bool
	decided bool
}

func (a *stubAuth) Decide(_ context.Context, allowed bool, _, _ string) error {
	a.allowed = allowed
	a.decided = true
	return nil
}

func (a *stubAuth) InForce(_ context.Context) (bool, string, bool, error) {
	return a.allowed, "", a.decided, nil
}

// stubCatalog reports the roles of the catalog.
type stubCatalog struct {
	roles   []governance.AgentProfile
	seeded  []string
	updated []governance.AgentProfile
}

func (c *stubCatalog) List(_ context.Context) ([]governance.AgentProfile, error) {
	return c.roles, nil
}

func (c *stubCatalog) Seed(_ context.Context) ([]string, error) {
	return c.seeded, nil
}

func (c *stubCatalog) UpdateRole(_ context.Context, profile governance.AgentProfile) error {
	c.updated = append(c.updated, profile)
	return nil
}

// TestTheSetupBeginsOnTheMenu covers the home of the setup: it offers what
// the machine can be asked to do, and the person chooses.
func TestTheSetupBeginsOnTheMenu(t *testing.T) {
	m := New(nil)
	if m.Screen != ScreenMenu {
		t.Fatalf("the setup begins on %q, want the menu", m.Screen)
	}
	view := m.View()
	for _, option := range []string{"Instalar la configuracion", "Configurar roles", "Salir"} {
		if !strings.Contains(view, option) {
			t.Errorf("the menu does not offer %q: %s", option, view)
		}
	}
	if strings.Contains(view, "Detectar los agentes") {
		t.Error("the menu still offers the removed detect entry")
	}
}

// TestTheMenuMovesAndChooses covers the navigation of the menu and the
// choice of the models.
func TestTheMenuMovesAndChooses(t *testing.T) {
	detector := &stubDetector{}
	m := New(detector)

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	if m.Menu.Picker.Cursor != 1 {
		t.Fatalf("the cursor is at %d, want the providers", m.Menu.Picker.Cursor)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	if m.Menu.Picker.Cursor != 2 {
		t.Fatalf("the cursor is at %d, want the global roles", m.Menu.Picker.Cursor)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.Screen != ScreenModels {
		t.Fatalf("the menu moved to %q, want the models", m.Screen)
	}
	if cmd == nil {
		t.Error("the choice does not load the models")
	}
}

// TestTheMenuStartsTheInstallation covers the other choice of the menu.
func TestTheMenuStartsTheInstallation(t *testing.T) {
	m := New(&stubDetector{})
	m.Catalog = &stubCatalog{}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.Screen != ScreenDetection {
		t.Fatalf("the menu moved to %q, want the detection", m.Screen)
	}
	if cmd == nil {
		t.Error("the choice does not detect the agents")
	}
}

// TestTheDetectionShowsWhatTheMachineHas covers the screen that reports the
// agents: the result of the detection reaches the model.
func TestTheDetectionShowsWhatTheMachineHas(t *testing.T) {
	origLookPath := requirementLookPath
	t.Cleanup(func() { requirementLookPath = origLookPath })
	requirementLookPath = func(file string) (string, error) {
		if file == "npx" {
			return "/usr/bin/npx", nil
		}
		return "", context.DeadlineExceeded
	}

	detector := &stubDetector{results: []agents.Detection{
		{ID: "claude", Status: agents.AgentStatusInstalled, Version: "1.2.3"},
		{ID: "codex", Status: agents.AgentStatusNotInstalled},
	}}
	m := New(detector)
	m.Screen = ScreenDetection

	updated, _ := m.Update(detectionMsg{results: detector.results})
	m = updated.(Model)
	if m.Detection.Loading {
		t.Error("the detection is still loading")
	}
	view := m.View()
	if !strings.Contains(view, "claude") || !strings.Contains(view, "1.2.3") {
		t.Errorf("the detection does not show the agent: %s", view)
	}
	if !strings.Contains(view, "codex") {
		t.Errorf("the detection does not show the agent that is missing: %s", view)
	}
	if !strings.Contains(view, "Requisitos del sistema") || !strings.Contains(view, "npx") || strings.Contains(view, "npm  ") {
		t.Errorf("the detection does not show the system requirements panel: %s", view)
	}
}

// TestTheDetectionReportsAFailure covers the failure of the detection: it is
// shown, and it is not read as a machine without agents.
func TestTheDetectionReportsAFailure(t *testing.T) {
	m := New(&stubDetector{})
	m.Screen = ScreenDetection

	updated, _ := m.Update(detectionMsg{err: context.DeadlineExceeded})
	m = updated.(Model)
	if m.Detection.Err == nil {
		t.Fatal("the failure of the detection was not reported")
	}
	if !strings.Contains(m.View(), "deadline exceeded") {
		t.Errorf("the screen does not show the failure: %s", m.View())
	}
}

// TestTheDetectionGoesBackToTheMenu covers the way back: a person who
// changes their mind has to be able to.
func TestTheDetectionGoesBackToTheMenu(t *testing.T) {
	m := New(&stubDetector{})
	m.Screen = ScreenDetection
	m.Previous = ScreenMenu

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Screen != ScreenMenu {
		t.Fatalf("the setup moved to %q, want the menu", m.Screen)
	}
}

func TestDelegationModeShowsSavedStateAndDoesNotWriteOnEsc(t *testing.T) {
	config := &stubConfig{}
	auth := &stubAuth{allowed: true, decided: true}
	m := New(nil)
	m.Config, m.Auth = config, auth
	m.Menu.Picker.Cursor = menuDelegationMode
	updated, load := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	updated, _ = m.Update(load())
	m = updated.(Model)
	if m.DelegationMode.Choice.Cursor != delegationModeMultiProvider || !strings.Contains(m.viewDelegationMode(), "Autorización guardada: autorizada") {
		t.Fatal("the saved decisions were not loaded and shown as selected")
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if !auth.decided || !auth.allowed || config.multiProviderSet || m.Screen != ScreenMenu {
		t.Fatal("Esc changed a saved decision or failed to return to the menu")
	}
}

func TestDelegationModeWritesBothSettingsWithoutApplying(t *testing.T) {
	config := &stubConfig{}
	auth := &stubAuth{}
	manifest := &stubManifest{}
	applier := &stubApply{}
	m := New(nil)
	m.Config, m.Auth, m.Manifest, m.Apply = config, auth, manifest, applier
	m.Menu.Picker.Cursor = menuDelegationMode
	updated, load := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	updated, _ = m.Update(load())
	m = updated.(Model)
	if m.Screen != ScreenDelegationMode {
		t.Fatalf("screen = %q, want delegation mode", m.Screen)
	}
	// An undecided authorization initializes to the native, deny-by-default
	// option. The user explicitly opts into multi-provider delegation.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = updated.(Model)
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("saving delegation settings did not return a command")
	}
	updated, _ = m.Update(cmd())
	m = updated.(Model)
	if !auth.decided || !auth.allowed || !config.multiProviderSet || !config.multiProvider {
		t.Fatal("both the authorization and delegation mode were not persisted")
	}
	if m.Screen != ScreenMenu {
		t.Fatalf("screen = %q, want menu", m.Screen)
	}
	if !m.State.Decided || !m.State.Delegated || !m.State.MultiProvider || m.SingleProvider {
		t.Fatal("the menu state did not refresh after saving delegation settings")
	}
	if manifest.targets.Agents != nil || applier.calls != 0 {
		t.Fatal("delegation settings wrote the manifest or published skills")
	}
}

func TestFailedManifestSaveStopsBeforeApply(t *testing.T) {
	manifestErr := errors.New("manifest write failed")
	manifest := &stubManifest{err: manifestErr}
	applier := &stubApply{}
	m := New(nil)
	m.Screen = ScreenSkills
	m.Manifest = manifest
	m.Apply = applier
	m.Skills.Loaded = true

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd != nil || applier.calls != 0 || m.Screen != ScreenSkills {
		t.Fatal("the installation proceeded after the manifest failed to save")
	}
	if !errors.Is(m.Skills.Err, manifestErr) {
		t.Fatalf("manifest error = %v, want %v", m.Skills.Err, manifestErr)
	}
}

func TestEscFromDelegationModeDoesNotWriteEitherSetting(t *testing.T) {
	config := &stubConfig{}
	auth := &stubAuth{}
	m := New(nil)
	m.Config, m.Auth = config, auth
	m.Menu.Picker.Cursor = menuDelegationMode
	updated, load := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	updated, _ = m.Update(load())
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if auth.decided || config.multiProviderSet || m.Screen != ScreenMenu {
		t.Fatal("Esc from delegation mode wrote a setting or failed to return to the menu")
	}
}

// TestTheModelsAreChosenAndWritten covers the screen that picks the model
// of each role: the assignment is written the moment the person chooses, and
// the screen goes back to the roles.
func TestTheModelsAreChosenAndWritten(t *testing.T) {
	config := &stubConfig{}
	m := New(&stubDetector{})
	m.Config = config
	m.Screen = ScreenModels

	updated, _ := m.Update(modelsMsg{offers: []governance.AgentOffer{{
		Agent:       governance.AgentClaude,
		DisplayName: "Claude Code",
		Provider:    governance.ProviderClaude,
		Models: []governance.ModelCatalogEntry{
			{ID: "model-a", Provider: governance.ProviderClaude, Agent: governance.AgentClaude},
		},
	}}})
	m = updated.(Model)

	// Every role takes the first model of the agent: the roles, the agents
	// and the models are three levels, and the choice goes back to the
	// roles.
	for i := 0; i < len(modelRoles); i++ {
		for level := 0; level < 3; level++ {
			updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m = updated.(Model)
		}
		if m.Models.Level != modelsLevelRoles {
			t.Fatalf("the screen stayed at level %v, want the roles", m.Models.Level)
		}
		if i < len(modelRoles)-1 {
			updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
			m = updated.(Model)
		}
	}
	if !config.written {
		t.Fatal("the assignments were not written")
	}
	if config.assignments.OrchestratorModel != "model-a" {
		t.Errorf("the orchestrator runs %q, want model-a", config.assignments.OrchestratorModel)
	}
	if config.assignments.ReviewerModel != "model-a" {
		t.Errorf("the reviewer runs %q, want model-a", config.assignments.ReviewerModel)
	}
	if config.assignments.ImplementerModel != "model-a" {
		t.Errorf("the implementer runs %q, want model-a", config.assignments.ImplementerModel)
	}
}

// TestTheMenuQuits covers the way out of the setup.
func TestTheMenuQuits(t *testing.T) {
	m := New(&stubDetector{})
	m.Menu.Picker.Move(len(menuOptions()) - 1)

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if !m.Quitting {
		t.Error("the setup did not quit")
	}
	if cmd == nil {
		t.Error("the quit does not stop the program")
	}
}

// TestTheMenuQuitsWithTheLetterItPromises covers the hint of the menu: it
// says that q quits, so q quits. A hint that lies is worse than no hint.
func TestTheMenuQuitsWithTheLetterItPromises(t *testing.T) {
	m := New(&stubDetector{})
	if !strings.Contains(strings.ToLower(m.View()), "q") || !strings.Contains(strings.ToLower(m.View()), "salir") {
		t.Fatalf("the menu does not promise to quit with q: %s", m.View())
	}
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	model := updated.(Model)
	if !model.Quitting {
		t.Error("q did not quit the setup")
	}
	if cmd == nil {
		t.Error("the quit does not stop the program")
	}
}

// TestTheDetectionReturnsToTheMenuWithEnter covers the detection screen:
// Enter goes back to the menu it came from, the way its hint says.
func TestTheDetectionReturnsToTheMenuWithEnter(t *testing.T) {
	m := New(&stubDetector{})
	m.Screen = ScreenDetection
	m.Previous = ScreenMenu

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model := updated.(Model)
	if model.Screen != ScreenMenu {
		t.Fatalf("the detection moved to %q, want the menu", model.Screen)
	}
	if model.Quitting {
		t.Error("enter quit the whole setup")
	}
}

// TestTheInterfaceFitsTheTerminal covers the width: a paragraph that is not
// wrapped is a paragraph that another terminal shows cut in half, and the
// field that takes the credential has to be as wide as the terminal allows.
func TestTheInterfaceFitsTheTerminal(t *testing.T) {
	m := New(&stubDetector{})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 40, Height: 20})
	m = updated.(Model)

	if m.Width != 40 {
		t.Fatalf("the width is %d, want 40", m.Width)
	}
	for _, line := range strings.Split(m.View(), "\n") {
		if lipgloss.Width(line) > 40 {
			t.Errorf("the line is %d columns wide, want at most 40: %q", lipgloss.Width(line), line)
		}
	}
}
