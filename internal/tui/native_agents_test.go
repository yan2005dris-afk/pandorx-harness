package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type fakeNativeAgents struct {
	saved   map[string]map[string]string
	choices map[string][]string
	sets    [][3]string
}

func (f *fakeNativeAgents) NativeAgents(context.Context) (map[string]map[string]string, error) {
	return f.saved, nil
}

func (f *fakeNativeAgents) SetNativeAgent(_ context.Context, host, role, agent string) error {
	f.sets = append(f.sets, [3]string{host, role, agent})
	if f.saved == nil {
		f.saved = map[string]map[string]string{}
	}
	if f.saved[host] == nil {
		f.saved[host] = map[string]string{}
	}
	if agent == "" {
		delete(f.saved[host], role)
	} else {
		f.saved[host][role] = agent
	}
	return nil
}

func (f *fakeNativeAgents) NativeAgentHosts() []string { return []string{"claude-code", "codex"} }

func (f *fakeNativeAgents) NativeAgentChoices(host string) []string { return f.choices[host] }

func press(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	updated, cmd := m.Update(msg)
	m = updated.(Model)
	for cmd != nil {
		next := cmd()
		if next == nil {
			break
		}
		updated, cmd = m.Update(next)
		m = updated.(Model)
	}
	return m
}

func TestNativeAgentsScreenAssignsAndRestoresARole(t *testing.T) {
	config := &delegationModeConfig{stubConfig: &stubConfig{}}
	auth := &delegationModeAuth{decided: true}
	m := openDelegationMode(t, config, auth)
	fake := &fakeNativeAgents{choices: map[string][]string{"claude-code": {"senior-dev", "implementer"}}}
	m.NativeAgentsConfig = fake

	m = press(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if m.Screen != ScreenNativeAgents {
		t.Fatalf("screen = %v, want native agents", m.Screen)
	}
	view := m.viewNativeAgents()
	if !strings.Contains(view, "claude-code") || !strings.Contains(view, "implementer") {
		t.Fatalf("view misses rows:\n%s", view)
	}
	// Rows: hosts sorted, roles in order; claude-code/implementer is row 2.
	m = press(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = press(t, m, tea.KeyMsg{Type: tea.KeyDown})
	m = press(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if len(fake.sets) != 1 || fake.sets[0] != [3]string{"claude-code", "implementer", "senior-dev"} {
		t.Fatalf("sets = %v, want claude-code implementer senior-dev", fake.sets)
	}
	if !strings.Contains(m.viewNativeAgents(), "senior-dev") {
		t.Fatal("view does not show the saved agent")
	}
	// Back to the default (the role name), stored as no entry.
	m = press(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	if last := fake.sets[len(fake.sets)-1]; last != [3]string{"claude-code", "implementer", ""} {
		t.Fatalf("last set = %v, want reset to default", last)
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.Screen != ScreenDelegationMode {
		t.Fatalf("esc returns to %v, want delegation mode", m.Screen)
	}
}

func TestNativeAgentsKeyIsInertWithoutConfigurator(t *testing.T) {
	m := openDelegationMode(t, &delegationModeConfig{stubConfig: &stubConfig{}}, &delegationModeAuth{decided: true})
	m = press(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if m.Screen != ScreenDelegationMode {
		t.Fatalf("screen = %v, want to stay", m.Screen)
	}
}

func TestNativeAgentsScreenDoesNotEmbedRoleModelsBlock(t *testing.T) {
	config := &delegationModeConfig{stubConfig: &stubConfig{}}
	auth := &delegationModeAuth{decided: true}
	m := openDelegationMode(t, config, auth)
	m.NativeAgentsConfig = &fakeNativeAgents{}

	m = press(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if m.Screen != ScreenNativeAgents {
		t.Fatalf("screen = %v, want native agents", m.Screen)
	}
	view := m.viewNativeAgents()
	if strings.Contains(view, "Modelos por rol (subagentes nativos)") {
		t.Fatalf("expected embedded role models block to be removed from native agents screen:\n%s", view)
	}
}
