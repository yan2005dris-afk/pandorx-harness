package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	agentsfs "github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
)

// probeRunInstall drives the installation of the real composition and returns
// the model that was used.
func probeRunInstall(t *testing.T, m tui.Model) tui.Model {
	t.Helper()
	// The setup does not ask for the credentials: the chat does. The
	// machine may still have one, and the models it can pay for are the
	// ones of its providers.
	t.Setenv("GEMINI_API_KEY", "sk-ant-probe-key")

	// menu -> install -> the agents
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if m.Screen != tui.ScreenDetection {
		t.Fatalf("the installation did not start: %q", m.Screen)
	}
	// the detection arrives as a message
	up, _ = m.Update(cmd())
	m = up.(tui.Model)

	// the person chooses the first agent the machine has
	m = probeChooseAgent(t, m)

	// detection -> configurations
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if m.Screen != tui.ScreenConfigurations {
		t.Fatalf("the installation did not reach the configurations: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the roles arrive as a message
	m = up.(tui.Model)

	// configurations -> the MCP servers
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if m.Screen != tui.ScreenMCPServers {
		t.Fatalf("the installation did not reach the MCP servers: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the servers arrive as a message
	m = up.(tui.Model)

	// Deselect all MCP servers so batch install does not intercept
	for id := range m.MCPServers.Checklist.Selected {
		m.MCPServers.Checklist.Selected[id] = false
	}
	// the MCP servers -> the skills
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if m.Screen != tui.ScreenSkills {
		t.Fatalf("the installation did not reach the skills: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the skills arrive as a message
	m = up.(tui.Model)

	// the skills -> applying
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if m.Screen != tui.ScreenApplying || cmd == nil {
		t.Fatalf("the installation did not reach the applying: %q", m.Screen)
	}
	// the apply publishes the skills and answers with what it wrote.
	// If a batch install command was returned (for uninstalled skills), drive it
	// to completion until the apply step runs.
	msg := cmd()
	for msg != nil {
		up, cmd = m.Update(msg)
		m = up.(tui.Model)
		if cmd == nil {
			break
		}
		msg = cmd()
	}
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if m.Screen != tui.ScreenComplete {
		t.Fatalf("the installation did not reach the last screen: %q", m.Screen)
	}
	return m
}

func probeSetDelegation(t *testing.T, m tui.Model, allowed bool) tui.Model {
	t.Helper()
	if m.Screen != tui.ScreenMenu {
		t.Fatalf("expected setup menu, got %v", m.Screen)
	}
	for m.Menu.Picker.Selected() != "Modo de delegación" {
		up, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = up.(tui.Model)
	}
	up, read := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if read == nil {
		t.Fatal("opening delegation settings did not return a read command")
	}
	up, _ = m.Update(read())
	m = up.(tui.Model)
	want := 1
	if allowed {
		want = 0
	}
	for m.DelegationMode.Choice.Cursor < want {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = up.(tui.Model)
	}
	for m.DelegationMode.Choice.Cursor > want {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
		m = up.(tui.Model)
	}
	up, save := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if save == nil {
		t.Fatal("saving delegation settings did not return a command")
	}
	up, _ = m.Update(save())
	return up.(tui.Model)
}

// probeChooseAgent chooses the first agent the machine has.
//
// The detection lists the registry, and an agent that is not installed has
// no home to write in, so the cursor walks to the first one that is.
func probeChooseAgent(t *testing.T, m tui.Model) tui.Model {
	t.Helper()
	for i, result := range m.Detection.Results {
		if result.Status != agents.AgentStatusInstalled {
			continue
		}
		for j := 0; j < i; j++ {
			up, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
			m = up.(tui.Model)
		}
		up, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
		return up.(tui.Model)
	}
	t.Fatalf("the machine has no agent installed: %+v", m.Detection.Results)
	return m
}

// probeWriteSkill writes the body of a skill in the canonical layer of the
// home, so the apply finds a body to publish.
func probeWriteSkill(t *testing.T, home, name string) {
	t.Helper()
	dir := filepath.Join(home, ".agents", "skills", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	body := "---\nname: " + name + "\ndescription: the skill the probe writes\n---\n\n# " + name + "\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatalf("write the body: %v", err)
	}
}

func probeHash(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "<absent>"
		}
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// TestProbeTheSetupWritesTheMachine proves the scope of every write of the
// real composition: the decision in the home of the machine, and nothing in
// the workspace. The configuration of the machine is not written here: the
// models are chosen from the menu, and the credentials in the chat.
func TestProbeTheSetupWritesTheMachine(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	// The body of the skill the setup is going to publish. It is already
	// in the canonical layer, which is what happens when the person
	// installed the skill before pandorx knew about it.
	probeWriteSkill(t, home, "rtk")

	m, closeFn, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}
	m = probeRunInstall(t, m)
	closeFn()

	machineConfig := filepath.Join(home, ".pandorx", "config.json")
	if _, err := os.Stat(machineConfig); err == nil {
		t.Error("the installation wrote the configuration of the machine")
	}
	projectConfig := filepath.Join(ws, ".pandorx", "config.json")
	if raw, err := os.ReadFile(projectConfig); err == nil {
		t.Errorf("the setup wrote in the workspace:\n%s", raw)
	}

	// Installation does not write the separate delegation policy.
	policy := filepath.Join(home, ".pandorx", "delegation.json")
	if _, err := os.Stat(policy); !os.IsNotExist(err) {
		t.Errorf("the installation wrote delegation policy: %v", err)
	}

	// the catalog of the roles is the one of the machine
	if _, err := os.Stat(filepath.Join(home, ".pandorx", "capabilities.db")); err != nil {
		t.Errorf("the catalog of the machine was not written: %v", err)
	}

	// the choice of the person is recorded, so it survives the closing of
	// the setup
	manifest, exists, err := (&agentsfs.ManifestStoreFS{HomeDir: home}).Read(context.Background())
	if err != nil {
		t.Fatalf("the manifest of the machine: %v", err)
	}
	if !exists {
		t.Fatal("the manifest of the machine was not written")
	}
	if len(manifest.Global.Targets.Skills) == 0 {
		t.Errorf("the manifest of the machine holds no skill: %+v", manifest.Global.Targets)
	}
	if len(manifest.Global.Targets.Agents) == 0 {
		t.Errorf("the manifest of the machine holds no agent: %+v", manifest.Global.Targets)
	}

	// the skills reached the home of the chosen agent
	if len(manifest.Global.Canonical) == 0 {
		t.Fatalf("the manifest says no body was published: %+v", manifest.Global)
	}
	// The order of the published bodies is not a promise: the body of the
	// skill the probe installed is the one that has to be there.
	var canonical *agents.CanonicalSkill
	for i := range manifest.Global.Canonical {
		if manifest.Global.Canonical[i].ID == "rtk" {
			canonical = &manifest.Global.Canonical[i]
		}
	}
	if canonical == nil {
		t.Fatalf("the body of rtk was not published: %+v", manifest.Global.Canonical)
	}
	if _, err := os.Stat(canonical.Path); err != nil {
		t.Errorf("the body is not where the manifest says: %v", err)
	}
	published := 0
	for id, agent := range manifest.Global.Published {
		for _, skill := range agent.Skills {
			if skill.ID != "rtk" {
				continue
			}
			published++
			if _, err := os.Lstat(skill.Target); err != nil {
				t.Errorf("the reference of %s is not where the manifest says: %v", id, err)
			}
		}
	}
	if published == 0 {
		t.Errorf("the manifest says no agent received the skill: %+v", manifest.Global.Published)
	}
}

func TestProbeTheDelegationPolicyCanBeWrittenFromTheMenu(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)
	m, closeFn, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}
	defer closeFn()
	probeSetDelegation(t, m, false)
	raw, err := os.ReadFile(filepath.Join(home, ".pandorx", "delegation.json"))
	if err != nil || !strings.Contains(string(raw), `"allowed": false`) {
		t.Fatalf("the menu did not persist the denied policy: %s (%v)", raw, err)
	}
}

// TestProbeTheInstallationIsIdempotent proves the installation can be
// repeated: the roles do not duplicate and what was already right does not
// change.
func TestProbeTheInstallationIsIdempotent(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	machineConfig := filepath.Join(home, ".pandorx", "config.json")
	projectConfig := filepath.Join(ws, ".pandorx", "config.json")

	// the first installation
	m, closeFn, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}
	m = probeRunInstall(t, m)
	roles1, err := m.Catalog.List(context.Background())
	if err != nil {
		t.Fatalf("the roles: %v", err)
	}
	closeFn()
	hashMachine1 := probeHash(t, machineConfig)
	hashProject1 := probeHash(t, projectConfig)

	// the second installation
	m2, closeFn2, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}
	m2 = probeRunInstall(t, m2)
	roles2, err := m2.Catalog.List(context.Background())
	if err != nil {
		t.Fatalf("the roles: %v", err)
	}
	closeFn2()

	if len(roles1) != len(roles2) {
		t.Errorf("the roles went from %d to %d: the seed is not idempotent", len(roles1), len(roles2))
	}
	if got := probeHash(t, machineConfig); got != hashMachine1 {
		t.Errorf("the configuration of the machine changed:\n%s\n%s", hashMachine1, got)
	}
	if got := probeHash(t, projectConfig); got != hashProject1 {
		t.Errorf("the configuration of the workspace changed:\n%s\n%s", hashProject1, got)
	}
}

// TestProbeTheSetupFromTheHomeDirectory proves the setup works when it is
// run from the home of the machine, where the configuration of the machine
// and the configuration of the workspace are the same file.
func TestProbeTheSetupFromTheHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(home)

	m, closeFn, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}
	m = probeRunInstall(t, m)
	closeFn()

	// The models are chosen from the menu. With the home as the workspace,
	// the configuration of the machine and the configuration of the
	// workspace are the same file.
	models, closeModels, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}
	defer closeModels()
	probeChooseModels(t, models)

	raw, err := os.ReadFile(filepath.Join(home, ".pandorx", "config.json"))
	if err != nil {
		t.Fatalf("the configuration was not written: %v", err)
	}
	// The role assignments are the machine's: the setup configures the
	// machine, and a project overrides them later.
	if !strings.Contains(string(raw), "orchestrator_model") {
		t.Errorf("the role assignments are not in the configuration of the machine:\n%s", raw)
	}
	// The model chosen is one the machine can pay for: the agents that
	// carry their own session are the ones on offer, because the catalog
	// holds no model of the runtime whose credential the machine has.
	if !probeModelIsOnOffer(t, string(raw)) {
		t.Errorf("the model chosen is not in the configuration of the machine:\n%s", raw)
	}
}

// probeModelIsOnOffer says whether the orchestrator model written in the
// configuration is one the machine could pay for.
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

// probeChooseModels drives the menu into the screen of the models and picks
// the first model for every role.
func probeChooseModels(t *testing.T, m tui.Model) {
	t.Helper()
	// menu -> the models (Configurar roles is the fourth entry)
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = up.(tui.Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = up.(tui.Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = up.(tui.Model)
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if m.Screen != tui.ScreenModels {
		t.Fatalf("the menu moved to %q, want the models", m.Screen)
	}
	up, _ = m.Update(cmd())
	m = up.(tui.Model)
	// The roles, the agents and the models are three levels: the choice
	// writes the assignment of the role and goes back to the roles.
	for i := 0; i < 3; i++ {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the agents
		m = up.(tui.Model)
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the models
		m = up.(tui.Model)
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the model is chosen
		m = up.(tui.Model)
		if i < 2 {
			up, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown}) // the next role
			m = up.(tui.Model)
		}
	}
}

// TestProbeTheInstallerDetectsMiniMaxCode proves that the installer reads the
// same registry as the CLI, and that MiniMax Code is in it. An agent that is
// not in the registry cannot be detected and cannot be chosen.
func TestProbeTheInstallerDetectsMiniMaxCode(t *testing.T) {
	svc := newDetectionService()
	detections, err := svc.Detect(context.Background(), nil)
	if err != nil {
		t.Fatalf("the detection failed: %v", err)
	}

	var found bool
	for _, d := range detections {
		if d.ID != agents.AgentMCode {
			continue
		}
		found = true
		if d.Status == agents.AgentStatusInstalled && d.Version == "" {
			t.Errorf("the installed agent %q has no version", d.ID)
		}
	}
	if !found {
		t.Fatalf("the registry the installer reads does not include MiniMax Code: %d agents", len(detections))
	}
}

// TestProbeTheDetectionOfTheRealMachine proves the detection screen shows
// what the machine really has, the version of an installed agent included.
func TestProbeTheDetectionOfTheRealMachine(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	m := tui.New(newDetectionService())
	results, err := m.Detect.Detect(context.Background(), nil)
	if err != nil {
		t.Fatalf("the detection failed: %v", err)
	}
	if len(results) == 0 {
		t.Logf("no agent is installed in this machine; the screen still reports the state")
		return
	}
	found := false
	for _, d := range results {
		if d.Status == agents.AgentStatusInstalled {
			found = true
			if d.Version == "" {
				t.Errorf("the installed agent %q has no version", d.ID)
			}
		}
	}
	if !found {
		t.Logf("no agent is installed in this machine; the screen still reports the state")
	}
	view := m.View()
	t.Logf("the menu:\n%s", view)
}

// TestProbeTheSeedRetiresWhatPandorxOfferedAndNobodyTouched proves the
// retirement on the catalog of this machine.
//
// The real catalog is copied into a temporary home and the seed runs there:
// the machine keeps its catalog, and the copy proves that the server the old
// seed put in it is taken out when the seed runs again.
func TestProbeTheSeedRetiresWhatPandorxOfferedAndNobodyTouched(t *testing.T) {
	real := filepath.Join(os.Getenv("HOME"), ".pandorx", "capabilities.db")
	if _, err := os.Stat(real); err != nil {
		t.Skipf("this machine has no global catalog: %v", err)
	}

	home := t.TempDir()
	dir := filepath.Join(home, ".pandorx")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	raw, err := os.ReadFile(real)
	if err != nil {
		t.Fatalf("read the catalog: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "capabilities.db"), raw, 0o600); err != nil {
		t.Fatalf("copy the catalog: %v", err)
	}

	caps := &setupCapabilities{home: home}
	if err := caps.SeedMCPServers(context.Background()); err != nil {
		t.Fatalf("seed the copy of the catalog: %v", err)
	}

	servers, err := orchsqlite.NewGlobalCatalogReader(home).ListMCPServers(context.Background())
	if err != nil {
		t.Fatalf("the servers of the copy: %v", err)
	}
	for _, server := range servers {
		if server.ID == "deepwiki" {
			t.Error("deepwiki is still in the catalog after the seed")
		}
	}
	t.Logf("the copy of the catalog of this machine holds %d servers after the seed", len(servers))
}
