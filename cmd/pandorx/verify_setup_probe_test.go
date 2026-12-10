package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
)

// vsType sends every character of s as its own key, the way a person types.
func vsType(t *testing.T, m tui.Model, s string) tui.Model {
	t.Helper()
	for _, r := range s {
		up, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = up.(tui.Model)
	}
	return m
}

func vsHash(t *testing.T, path string) string {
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

func vsTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			rel, _ := filepath.Rel(root, path)
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return out
}

// vsInstall drives the real composition of the setup, from the menu to the
// last screen, and returns the model that was used.
//
// The installation does not ask for the credential: the models it offers are
// the ones the machine already pays for, and with none the roles are
// installed without one.
func vsInstall(t *testing.T) (tui.Model, func()) {
	t.Helper()
	// The setup does not ask for the credential: the chat does. The machine
	// may still have one, and the models it can pay for are the ones of its
	// providers.
	t.Setenv("GEMINI_API_KEY", "sk-ant-probe-key")

	m, closeFn, err := newSetupModel()
	if err != nil {
		t.Fatalf("the model of the setup: %v", err)
	}

	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // menu -> detection
	m = up.(tui.Model)
	if m.Screen != tui.ScreenDetection {
		t.Fatalf("the installation did not start: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the agents arrive as a message
	m = up.(tui.Model)

	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // detection -> configurations
	m = up.(tui.Model)
	if m.Screen != tui.ScreenConfigurations {
		t.Fatalf("the installation did not reach the configurations: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the roles arrive as a message
	m = up.(tui.Model)

	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // configurations -> the MCP servers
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
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the MCP servers -> the skills
	m = up.(tui.Model)
	if m.Screen != tui.ScreenSkills {
		t.Fatalf("the installation did not reach the skills: %q", m.Screen)
	}
	up, _ = m.Update(cmd()) // the skills arrive as a message
	m = up.(tui.Model)
	// Do not install host tools as a side effect of an integration test.
	for id := range m.Skills.Checklist.Selected {
		m.Skills.Checklist.Selected[id] = false
	}

	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // the skills -> applying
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
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // -> complete
	m = up.(tui.Model)
	if m.Screen != tui.ScreenComplete {
		t.Fatalf("the installation did not reach the last screen: %q", m.Screen)
	}
	return m, closeFn
}

func vsSetDelegation(t *testing.T, m tui.Model, allowed bool) tui.Model {
	t.Helper()
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = up.(tui.Model)
	for m.Menu.Picker.Selected() != "Modo de delegación" {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = up.(tui.Model)
	}
	up, read := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	if read == nil {
		t.Fatal("opening delegation settings did not read the saved policy")
	}
	up, _ = m.Update(read())
	m = up.(tui.Model)
	want := 1 // denial is the safe default when no decision is saved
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

// TestVerifyTheSetupWritesTheMachine proves the scope of every write of the
// real composition: installation does not persist delegation policy, the
// credential, or workspace configuration.
func TestVerifyTheSetupWritesTheMachine(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	before := vsTree(t, ws)
	_, closeFn := vsInstall(t)
	defer closeFn()

	// The installation does not write the configuration of the machine: the
	// models are chosen from the menu and the credentials in the chat.
	if _, err := os.Stat(filepath.Join(home, ".pandorx", "config.json")); err == nil {
		t.Error("the installation wrote the configuration of the machine")
	}
	if _, err := os.Stat(filepath.Join(ws, ".pandorx", "config.json")); err == nil {
		t.Error("the setup wrote a configuration in the workspace")
	}
	if after := vsTree(t, ws); len(after) != len(before) {
		t.Errorf("the setup wrote in the workspace: before %v, after %v", before, after)
	}

	if _, err := os.Stat(filepath.Join(home, ".pandorx", "delegation.json")); !os.IsNotExist(err) {
		t.Errorf("the installation wrote the delegation policy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".pandorx", "capabilities.db")); err != nil {
		t.Errorf("the catalog of the machine was not written: %v", err)
	}
}

func TestVerifyDelegationCanBeConfiguredAfterInstallation(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	m, closeFn := vsInstall(t)
	defer closeFn()
	m = vsSetDelegation(t, m, true)
	if m.Screen != tui.ScreenMenu {
		t.Fatalf("saving the delegation policy returned to %q, want menu", m.Screen)
	}
	raw, err := os.ReadFile(filepath.Join(home, ".pandorx", "delegation.json"))
	if err != nil || !strings.Contains(string(raw), `"allowed": true`) {
		t.Fatalf("the separate configuration did not persist authorization: %s (%v)", raw, err)
	}
}

// TestVerifyTheCatalogOfTheMachineHoldsTheCapabilities proves that the two
// screens of the installation reach the catalog of the machine: the servers
// and the skills that are offered are the ones the catalog holds.
func TestVerifyTheCatalogOfTheMachineHoldsTheCapabilities(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	_, closeFn := vsInstall(t)
	defer closeFn()

	reader := orchsqlite.NewGlobalCatalogReader(home)
	servers, err := reader.ListMCPServers(context.Background())
	if err != nil {
		t.Fatalf("the MCP servers of the machine: %v", err)
	}
	if len(servers) != 0 {
		t.Fatalf("setup seeded MCP servers into the user's catalog: %v", servers)
	}

	skills, err := reader.ListSkills(context.Background())
	if err != nil {
		t.Fatalf("the skills of the machine: %v", err)
	}
	if len(skills) != len(governance.BuiltinSkills()) {
		t.Fatalf("the catalog of the machine holds %d skills, want %d", len(skills), len(governance.BuiltinSkills()))
	}
	held := map[string]bool{}
	for _, skill := range skills {
		if !skill.Recommended {
			t.Errorf("the skill %q is not recommended", skill.ID)
		}
		held[skill.ID] = true
	}
	if !held["pandorx"] {
		t.Error("the catalog of the machine does not hold the skill of pandorx")
	}
}

// TestVerifyTheChosenLevelLandsInTheCatalogOfTheMachine proves the write
// path of the level: the person moves the level of a role in the screen of
// the configurations, and the catalog of the machine holds it.
//
// The screen proves that the choice is written; this proves that it arrives
// where the installer is going to read it: the profile of the role, in the
// catalog of the machine.
func TestVerifyTheChosenLevelLandsInTheCatalogOfTheMachine(t *testing.T) {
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

	// menu -> install -> the agents
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	up, _ = m.Update(cmd())
	m = up.(tui.Model)

	// the agents -> the configurations
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)
	up, _ = m.Update(cmd()) // the roles arrive as a message
	m = up.(tui.Model)
	if m.Screen != tui.ScreenConfigurations {
		t.Fatalf("the installation did not reach the configurations: %q", m.Screen)
	}

	// the person asks for more explanation
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = up.(tui.Model)
	// and continues
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(tui.Model)

	profiles, err := orchsqlite.NewGlobalCatalogReader(home).ListAgentProfiles(context.Background())
	if err != nil {
		t.Fatalf("the roles of the machine: %v", err)
	}
	found := false
	for _, profile := range profiles {
		if profile.ID != "orchestrator" {
			continue
		}
		found = true
		if profile.Explanation != governance.ExplanationDetailed {
			t.Errorf("the level of the orchestrator is %q, want %q",
				profile.Explanation, governance.ExplanationDetailed)
		}
	}
	if !found {
		t.Errorf("the catalog of the machine does not hold the orchestrator: %v", profiles)
	}
}

// TestVerifyTheInstallationIsIdempotent proves the installation can be
// repeated: the roles do not duplicate and what was already right does not
// change.
func TestVerifyTheInstallationIsIdempotent(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(ws)

	machine := filepath.Join(home, ".pandorx", "config.json")
	policy := filepath.Join(home, ".pandorx", "delegation.json")

	m1, close1 := vsInstall(t)
	roles1, err := m1.Catalog.List(context.Background())
	if err != nil {
		t.Fatalf("the roles: %v", err)
	}
	close1()
	m1 = vsSetDelegation(t, m1, true)
	h1, p1 := vsHash(t, machine), vsHash(t, policy)

	m2, close2 := vsInstall(t)
	roles2, err := m2.Catalog.List(context.Background())
	if err != nil {
		t.Fatalf("the roles: %v", err)
	}
	close2()
	m2 = vsSetDelegation(t, m2, true)
	h2, p2 := vsHash(t, machine), vsHash(t, policy)

	if len(roles1) != len(roles2) {
		t.Errorf("the roles went from %d to %d: the seed duplicates", len(roles1), len(roles2))
	}
	if h1 != h2 {
		t.Errorf("the configuration of the machine changed:\n%s\n%s", h1, h2)
	}
	if p1 != p2 {
		t.Errorf("the decision changed:\n%s\n%s", p1, p2)
	}
}
