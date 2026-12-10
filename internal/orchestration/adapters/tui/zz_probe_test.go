package tui

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

	tea "github.com/charmbracelet/bubbletea"

	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	manageconfigfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// ---------- helpers ----------

func pKey(m Model, k tea.KeyType) Model {
	up, _ := m.Update(tea.KeyMsg{Type: k})
	return up.(Model)
}

func pRune(m Model, r rune) Model {
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	return up.(Model)
}

// pDetector counts the calls of the detection.
type pDetector struct {
	results []agents.Detection
	err     error
	calls   int
}

func (d *pDetector) Detect(_ context.Context, _ []agents.AgentID) ([]agents.Detection, error) {
	d.calls++
	return d.results, d.err
}

// pCatalog is the catalog of the roles.
type pCatalog struct {
	roles   []governance.AgentProfile
	seeded  []string
	seeds   int
	lists   int
	updated []governance.AgentProfile
}

func (c *pCatalog) List(_ context.Context) ([]governance.AgentProfile, error) {
	c.lists++
	return c.roles, nil
}

func (c *pCatalog) Seed(_ context.Context) ([]string, error) {
	c.seeds++
	return c.seeded, nil
}

func (c *pCatalog) UpdateRole(_ context.Context, profile governance.AgentProfile) error {
	c.updated = append(c.updated, profile)
	return nil
}

// pSyncer counts the calls of the sync.
type pSyncer struct {
	calls int
	err   error
}

func (s *pSyncer) Sync(_ context.Context) (*apply_skills.SyncReport, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return &apply_skills.SyncReport{
		AgentsUpdated: []string{"claude"},
		FilesWritten:  []string{"/home/person/.claude/skills/rtk"},
	}, nil
}

// pCapabilities is the catalog of the MCP servers and the skills.
type pCapabilities struct {
	servers []governance.MCPServer
	skills  []governance.Skill
	seeds   int
}

func (c *pCapabilities) ListMCPServers(_ context.Context) ([]governance.MCPServer, error) {
	return c.servers, nil
}
func (c *pCapabilities) SeedMCPServers(_ context.Context) error { c.seeds++; return nil }
func (c *pCapabilities) ListSkills(_ context.Context) ([]governance.Skill, error) {
	return c.skills, nil
}
func (c *pCapabilities) SeedSkills(_ context.Context) error { c.seeds++; return nil }

// pAuth records the decision about the delegation.
type pAuth struct {
	allowed bool
	reason  string
	source  string
	decided bool
}

func (a *pAuth) Decide(_ context.Context, allowed bool, reason, source string) error {
	a.allowed, a.reason, a.source, a.decided = allowed, reason, source, true
	return nil
}

func (a *pAuth) InForce(_ context.Context) (bool, string, bool, error) {
	return a.allowed, a.reason, a.decided, nil
}

// pPolicyAuth is the port of the decision, backed by the real store of the
// machine, the way cmd/pandorx/setup_cmd.go wires it.
type pPolicyAuth struct {
	store *govfs.DelegationPolicyStoreFS
}

func (a *pPolicyAuth) Decide(_ context.Context, allowed bool, reason, source string) error {
	return a.store.Save(governance.DelegationPolicy{Allowed: allowed, Reason: reason, Source: source})
}

func (a *pPolicyAuth) InForce(_ context.Context) (bool, string, bool, error) {
	policy, err := a.store.Load()
	if err != nil {
		return false, "", false, err
	}
	if policy == nil {
		return false, "", false, nil
	}
	return policy.Allowed, policy.Reason, true, nil
}

// ---------- INVARIANT 1: the menu is the home ----------

func TestProbe1TheSetupStartsOnTheMenu(t *testing.T) {
	m := New(&pDetector{})
	if m.Screen != ScreenMenu {
		t.Fatalf("the setup starts on %q, want the menu", m.Screen)
	}
	view := m.View()
	for _, want := range []string{"Instalar la configuracion", "Configurar roles", "Salir"} {
		if !strings.Contains(view, want) {
			t.Errorf("the menu does not offer %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Detectar los agentes") {
		t.Error("the menu still offers the removed detect entry")
	}
	if m.Menu.Picker.Cursor != 0 {
		t.Errorf("the cursor starts at %d, want the first entry", m.Menu.Picker.Cursor)
	}
}

func TestProbe1TheMenuCursorMovesWithArrowsAndJK(t *testing.T) {
	m := New(&pDetector{})
	m = pKey(m, tea.KeyDown)
	if m.Menu.Picker.Cursor != 1 {
		t.Fatalf("after down the cursor is at %d, want 1", m.Menu.Picker.Cursor)
	}
	m = pRune(m, 'j')
	if m.Menu.Picker.Cursor != 2 {
		t.Fatalf("after j the cursor is at %d, want 2", m.Menu.Picker.Cursor)
	}
	m = pKey(m, tea.KeyUp)
	if m.Menu.Picker.Cursor != 1 {
		t.Fatalf("after up the cursor is at %d, want 1", m.Menu.Picker.Cursor)
	}
	m = pRune(m, 'k')
	if m.Menu.Picker.Cursor != 0 {
		t.Fatalf("after k the cursor is at %d, want 0", m.Menu.Picker.Cursor)
	}
}

func TestProbe1EnterChoosesEveryEntryOfTheMenu(t *testing.T) {
	// The first entry installs the configuration.
	m := New(&pDetector{})
	m.Catalog = &pCatalog{}
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenDetection {
		t.Fatalf("enter on the first entry moved to %q, want the detection", m.Screen)
	}
	if cmd == nil {
		t.Fatal("enter on the first entry does not run the detection")
	}

	// The second entry synchronizes installed agents.
	m = New(&pDetector{})
	m.Syncer = &pSyncer{}
	m = pKey(m, tea.KeyDown)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenSyncing {
		t.Fatalf("enter on the second entry moved to %q, want sync", m.Screen)
	}

	// The third entry opens provider configuration.
	m = New(&pDetector{})
	m = pKey(m, tea.KeyDown)
	m = pKey(m, tea.KeyDown)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenProviders {
		t.Fatalf("enter on the third entry moved to %q, want providers", m.Screen)
	}

	// The fourth entry configures the roles.
	m = New(&pDetector{})
	for i := 0; i < 3; i++ {
		m = pKey(m, tea.KeyDown)
	}
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenModels {
		t.Fatalf("enter on the fourth entry moved to %q, want the models", m.Screen)
	}
	if cmd == nil {
		t.Fatal("enter on the third entry does not load the models")
	}

	// The fifth entry opens the unified delegation settings.
	m = New(&pDetector{})
	for i := 0; i < 4; i++ {
		m = pKey(m, tea.KeyDown)
	}
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenDelegationMode {
		t.Fatalf("enter on the fifth entry moved to %q, want delegation mode", m.Screen)
	}
	if cmd == nil {
		t.Fatal("enter on the fifth entry does not load the saved delegation settings")
	}

	// The second entry synchronizes installed agents.
	m = New(&pDetector{})
	m.Syncer = &pSyncer{}
	for i := 0; i < 1; i++ {
		m = pKey(m, tea.KeyDown)
	}
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenSyncing || cmd == nil {
		t.Fatalf("enter on the second entry moved to %q, want sync", m.Screen)
	}

	// The skills entry opens the skills manager.
	m = New(&pDetector{})
	for i := 0; i < menuSkillsManage; i++ {
		m = pKey(m, tea.KeyDown)
	}
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenSkillsManage {
		t.Fatalf("enter on skills entry moved to %q, want skills manager", m.Screen)
	}

	// The chat entry opens the chat screen.
	m = New(&pDetector{})
	for i := 0; i < menuChat; i++ {
		m = pKey(m, tea.KeyDown)
	}
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenChat || cmd == nil {
		t.Fatalf("enter on chat entry moved to %q or omitted the chat command", m.Screen)
	}

	// The last entry quits.
	m = New(&pDetector{})
	for i := 0; i < len(menuOptions())-1; i++ {
		m = pKey(m, tea.KeyDown)
	}
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if !m.Quitting {
		t.Fatal("enter on the last entry does not quit")
	}
	if cmd == nil {
		t.Fatal("the quit does not stop the program")
	}
}

// ---------- INVARIANT 2: the detection answers the menu ----------

func TestProbe2TheDetectionRunsAndShowsTheVersion(t *testing.T) {
	det := &pDetector{results: []agents.Detection{
		{ID: "claude", Status: agents.AgentStatusInstalled, Version: "2.1.7"},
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
	if !strings.Contains(view, "claude") || !strings.Contains(view, "2.1.7") {
		t.Errorf("the detection does not show the agent and its version:\n%s", view)
	}
	if !strings.Contains(view, "codex") {
		t.Errorf("the detection does not show the agent that is missing:\n%s", view)
	}
}

func TestProbe2TheFailureOfTheDetectionIsShownAndIsNotAnEmptyMachine(t *testing.T) {
	det := &pDetector{err: errors.New("the machine refused to be read")}
	m := New(det)
	m.Screen = ScreenDetection
	up, _ := m.Update(detectionMsg{err: det.err})
	m = up.(Model)
	view := m.View()
	if !strings.Contains(view, "the machine refused to be read") {
		t.Errorf("the failure is not shown:\n%s", view)
	}
	if strings.Contains(view, "No se encontro ningun agente") {
		t.Errorf("the failure is read as a machine without agents:\n%s", view)
	}
}

func TestProbe2EscFromTheDetectionReturnsToTheMenu(t *testing.T) {
	m := New(&pDetector{})
	m = pKey(m, tea.KeyDown)
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	m = pKey(m, tea.KeyEsc)
	if m.Screen != ScreenMenu {
		t.Fatalf("esc moved to %q, want the menu", m.Screen)
	}
}

// ---------- INVARIANT 3: the installation writes to the right places ----------

// pInstall drives the whole installation with the real configuration service
// and returns the model, the authentication and the paths it wrote.
// scopeConfigurator wraps the real manage_config.Service so it satisfies the
// tui.Configurator port, routing reads and writes to the requested layer.
type scopeConfigurator struct {
	svc *manage_config.Service
}

func newScopeConfigurator(svc *manage_config.Service) *scopeConfigurator {
	return &scopeConfigurator{svc: svc}
}

func (c *scopeConfigurator) SetAPIKey(ctx context.Context, provider, key string) error {
	return c.svc.SetAPIKey(ctx, provider, key)
}
func (c *scopeConfigurator) DeleteAPIKey(ctx context.Context, provider string) error {
	return c.svc.DeleteAPIKey(ctx, provider)
}
func (c *scopeConfigurator) GetAPIKey(ctx context.Context, provider string) (string, error) {
	return c.svc.GetAPIKey(ctx, provider)
}
func (c *scopeConfigurator) GetRoleAssignments(ctx context.Context) (governance.RoleAssignments, error) {
	return c.svc.GetRoleAssignments(ctx)
}
func (c *scopeConfigurator) GetConfiguredRoleAssignments(ctx context.Context) (governance.RoleAssignments, error) {
	return c.svc.GetConfiguredRoleAssignments(ctx)
}
func (c *scopeConfigurator) SetRoleAssignments(ctx context.Context, assignments governance.RoleAssignments) error {
	return c.svc.SetMachineRoleAssignments(ctx, assignments)
}
func (c *scopeConfigurator) GetAvailableModels(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	return c.svc.GetAvailableModels(ctx)
}
func (c *scopeConfigurator) AddCustomModel(ctx context.Context, entry governance.ModelCatalogEntry) error {
	return c.svc.AddCustomModel(ctx, entry)
}
func (c *scopeConfigurator) GetCombinedCatalog(ctx context.Context) ([]governance.ModelCatalogEntry, error) {
	return c.svc.GetCombinedCatalog(ctx)
}
func (c *scopeConfigurator) GetProviderMode(ctx context.Context, provider string) (string, error) {
	return c.svc.GetProviderMode(ctx, provider)
}
func (c *scopeConfigurator) SetProviderMode(ctx context.Context, provider, mode string) error {
	return c.svc.SetProviderMode(ctx, provider, mode)
}
func (c *scopeConfigurator) GetMultiProviderDelegation(ctx context.Context) (bool, error) {
	return c.svc.IsMultiProviderDelegationEnabled(ctx)
}
func (c *scopeConfigurator) SetMultiProviderDelegation(ctx context.Context, enabled bool) error {
	return c.svc.SetMultiProviderDelegation(ctx, enabled)
}

func pInstall(t *testing.T, home, ws string, allow bool) (Model, string, string) {
	t.Helper()
	// The setup does not ask for the credentials: the chat does. The
	// machine may still have one, and the models it can pay for are the
	// ones of its providers.
	t.Setenv("GEMINI_API_KEY", "sk-ant-probe-key")
	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("the store of the machine: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))
	policyPath, err := govfs.MachineDelegationPolicyPath(home)
	if err != nil {
		t.Fatalf("the policy of the machine: %v", err)
	}
	auth := &pPolicyAuth{store: govfs.NewDelegationPolicyStoreFS(policyPath)}

	m := New(&pDetector{})
	m.Config = newScopeConfigurator(svc)
	m.Catalog = &pCatalog{seeded: []string{"orchestrator"}}
	m.Auth = auth
	m.Capabilities = &pCapabilities{}
	m.Manifest = &stubManifest{}
	m.Apply = &stubApply{report: &apply_skills.Report{}}

	// menu -> install
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenDetection {
		t.Fatalf("the installation did not start: %q", m.Screen)
	}
	// the detection arrives as a message
	up, _ = m.Update(cmd())
	m = up.(Model)
	// detection -> configurations
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenConfigurations {
		t.Fatalf("the installation did not reach the configurations: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the roles arrive as a message
	m = up.(Model)
	// configurations -> the MCP servers
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenMCPServers {
		t.Fatalf("the installation did not reach the MCP servers: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the servers arrive as a message
	m = up.(Model)
	// the MCP servers -> the skills
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenSkills {
		t.Fatalf("the installation did not reach the skills: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the skills arrive as a message
	m = up.(Model)
	// the skills -> applying
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenApplying || cmd == nil {
		t.Fatalf("the installation did not reach applying: %q", m.Screen)
	}
	up, _ = m.Update(cmd())
	m = up.(Model)
	m = pKey(m, tea.KeyEnter)
	if m.Screen != ScreenComplete {
		t.Fatalf("the installation did not reach the last screen: %q", m.Screen)
	}
	// The mode and authorization are configured together after installation.
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = up.(Model)
	for m.Menu.Picker.Selected() != menuOptions()[menuDelegationMode] {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = up.(Model)
	}
	up, read := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(read())
	m = up.(Model)
	if allow && m.DelegationMode.Choice.Cursor != delegationModeMultiProvider {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
		m = up.(Model)
	}
	if !allow && m.DelegationMode.Choice.Cursor != delegationModeSingleProvider {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = up.(Model)
	}
	up, save := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(save())
	m = up.(Model)
	return m, machine.Path(), policyPath
}

// TestProbe3TheModelsAreWrittenAsTheRoleAssignments proves that the models
// the person chose are written as the role assignments. The models are
// configured from the menu: the installation does not ask for credentials, so
// it has no models to offer.
func TestProbe3TheModelsAreWrittenAsTheRoleAssignments(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)
	t.Setenv("GEMINI_API_KEY", "sk-ant-probe-key")

	machine, err := manageconfigfs.NewMachineConfigStoreFS(home)
	if err != nil {
		t.Fatalf("the store of the machine: %v", err)
	}
	svc := manage_config.NewService(machine, manageconfigfs.NewConfigStoreFS(ws))

	m := New(&pDetector{})
	m.Config = newScopeConfigurator(svc)
	m.Catalog = &pCatalog{}

	// menu -> the models (Configurar roles is the fourth entry)
	m = pKey(m, tea.KeyDown)
	m = pKey(m, tea.KeyDown)
	m = pKey(m, tea.KeyDown)
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenModels {
		t.Fatalf("the menu moved to %q, want the models", m.Screen)
	}
	up, _ = m.Update(cmd())
	m = up.(Model)
	// The roles, the agents and the models are three levels: the choice
	// writes the assignment of the role and goes back to the roles.
	for i := 0; i < len(modelRoles); i++ {
		m = pKey(m, tea.KeyEnter) // the agents
		m = pKey(m, tea.KeyEnter) // the models
		m = pKey(m, tea.KeyEnter) // the model is chosen
		if i < len(modelRoles)-1 {
			m = pKey(m, tea.KeyDown) // the next role
		}
	}
	if m.Models.Level != modelsLevelRoles {
		t.Fatalf("the models stayed at level %v, want the roles", m.Models.Level)
	}

	raw, err := os.ReadFile(filepath.Join(home, ".pandorx", "config.json"))
	if err != nil {
		t.Fatalf("the role assignments were not written: %v", err)
	}
	if !strings.Contains(string(raw), "orchestrator_model") {
		t.Errorf("the assignments are not in the configuration:\n%s", raw)
	}
	// The model picked for the first role is one the machine can pay for:
	// the agents that carry their own session are on offer, because the
	// catalog holds no model of the runtime whose credential the machine
	// has.
	if !probeModelIsOnOffer(t, string(raw)) {
		t.Errorf("the model picked was not one the machine can pay for:\n%s", raw)
	}
}

// probeModelIsOnOffer says whether the orchestrator model written in the
// configuration is one the machine could pay for.
//
// The probe holds no credential, so the only models on offer are the ones of
// the agents that carry their own session.
func probeModelIsOnOffer(t *testing.T, raw string) bool {
	t.Helper()
	for _, entry := range governance.DefaultModelCatalog() {
		if !strings.Contains(raw, `"orchestrator_model": "`+entry.ID+`"`) {
			continue
		}
		if binary, ok := governance.CLIBinaryFor[entry.Provider]; ok && binary != "" {
			if _, err := exec.LookPath(binary); err == nil {
				return true
			}
		}
		_, needed := governance.CredentialFor(entry.Provider)
		return !needed
	}
	return false
}

func TestProbe3TheDecisionIsWrittenAsThePersonTookIt(t *testing.T) {
	// deny
	home := t.TempDir()
	ws := t.TempDir()
	_, _, policyPath := pInstall(t, home, ws, false)
	raw, err := os.ReadFile(policyPath)
	if err != nil {
		t.Fatalf("the decision was not written: %v", err)
	}
	if !strings.Contains(string(raw), `"allowed": false`) {
		t.Errorf("the written decision is not the denial:\n%s", raw)
	}
	if !strings.Contains(string(raw), `"reason"`) {
		t.Errorf("the written decision has no reason:\n%s", raw)
	}

	// allow
	home2 := t.TempDir()
	ws2 := t.TempDir()
	_, _, policyPath2 := pInstall(t, home2, ws2, true)
	raw2, err := os.ReadFile(policyPath2)
	if err != nil {
		t.Fatalf("the decision was not written: %v", err)
	}
	if !strings.Contains(string(raw2), `"allowed": true`) {
		t.Errorf("the written decision is not the permission:\n%s", raw2)
	}
}

// ---------- INVARIANT 4: the flow returns ----------

func TestProbe4EscReturnsFromEveryScreen(t *testing.T) {
	cases := []struct {
		screen Screen
		prev   Screen
		want   Screen
	}{
		{ScreenDetection, ScreenMenu, ScreenMenu},
		{ScreenConfigurations, ScreenDetection, ScreenDetection},
		{ScreenMCPServers, ScreenConfigurations, ScreenConfigurations},
		{ScreenSkills, ScreenMCPServers, ScreenMCPServers},
		{ScreenModels, ScreenDetection, ScreenDetection},
		{ScreenApplying, ScreenMenu, ScreenMenu},
		{ScreenComplete, ScreenApplying, ScreenMenu},
	}
	for _, c := range cases {
		m := New(&pDetector{})
		m.Screen = c.screen
		m.Previous = c.prev
		m = pKey(m, tea.KeyEsc)
		if m.Screen != c.want {
			t.Errorf("esc from %q moved to %q, want %q", c.screen, m.Screen, c.want)
		}
	}
}

func TestProbe4TheSeedIsIdempotent(t *testing.T) {
	c := &pCatalog{}
	m := New(&pDetector{})
	m.Catalog = c
	// the roles are installed by the screen that configures them
	m.Screen = ScreenModels
	m.Previous = ScreenMenu
	_ = m.modelsCmd()()
	// the setup can be repeated: the menu offers the installation again
	m = pKey(m, tea.KeyEsc)
	if m.Screen != ScreenMenu {
		t.Fatalf("esc from the models did not return to the menu: %q", m.Screen)
	}
	m.Screen = ScreenModels
	_ = m.modelsCmd()()
	if c.seeds != 2 {
		t.Errorf("the seed ran %d times, want 2", c.seeds)
	}
}

// ---------- INVARIANT 5: the interface is an adapter ----------

func TestProbe5TheScreensReachTheWorldThroughThePorts(t *testing.T) {
	det := &pDetector{results: []agents.Detection{
		{ID: "opencode", Status: agents.AgentStatusInstalled, Version: "9.9.9"},
	}}
	m := New(det)
	m.Screen = ScreenDetection
	m.Previous = ScreenMenu
	m.Detection = Detection{Loading: true}
	cmd := m.detectCmd()
	msg := cmd()
	up, _ := m.Update(msg)
	m = up.(Model)
	if !strings.Contains(m.View(), "9.9.9") {
		t.Errorf("the screen does not show what the port said:\n%s", m.View())
	}
}

// ---------- INVARIANT 6: the detection runs in a command ----------

func TestProbe6TheModelsDoNotLoadInsideTheUpdate(t *testing.T) {
	det := &pDetector{results: []agents.Detection{{ID: "claude", Status: agents.AgentStatusInstalled}}}
	m := New(det)
	m.Config = &stubConfig{}
	m = pKey(m, tea.KeyDown)
	m = pKey(m, tea.KeyDown)
	m = pKey(m, tea.KeyDown)
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if det.calls != 0 {
		t.Fatalf("the detection ran %d times inside the update", det.calls)
	}
	if cmd == nil {
		t.Fatal("the update returned no command")
	}
	if _, ok := cmd().(modelsMsg); !ok {
		t.Fatal("the command does not carry the result of the models")
	}
	if det.calls != 0 {
		t.Fatalf("the detection ran %d times, want 0", det.calls)
	}
}

// ---------- the input of the credential is a masked field ----------
