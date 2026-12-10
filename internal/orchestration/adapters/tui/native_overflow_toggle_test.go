package tui

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type fakeOverflowConfig struct {
	allowed bool
	sets    []bool
}

func (f *fakeOverflowConfig) NativeOverflowAllowed(context.Context) (bool, error) {
	return f.allowed, nil
}
func (f *fakeOverflowConfig) SetNativeOverflow(_ context.Context, allowed bool) error {
	f.sets = append(f.sets, allowed)
	f.allowed = allowed
	return nil
}

func openWithOverflow(t *testing.T, multi bool, overflow *fakeOverflowConfig) Model {
	t.Helper()
	m := New(nil)
	m.Config = &delegationModeConfig{stubConfig: &stubConfig{}, enabled: multi}
	m.Auth = &delegationModeAuth{allowed: multi, decided: true}
	m.NativeOverflowConfig = overflow
	m.Menu.Picker.Cursor = menuDelegationMode
	return press(t, m, tea.KeyMsg{Type: tea.KeyEnter})
}

func TestNativeOverflowToggleInMultiProviderMode(t *testing.T) {
	overflow := &fakeOverflowConfig{}
	m := openWithOverflow(t, true, overflow)
	if view := m.viewDelegationMode(); !strings.Contains(view, "esperar en cola") {
		t.Fatalf("multi-provider view must show the overflow choice (off):\n%s", view)
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")})
	if len(overflow.sets) != 1 || !overflow.sets[0] {
		t.Fatalf("sets = %v, want [true]", overflow.sets)
	}
	if view := m.viewDelegationMode(); !strings.Contains(view, "subagente nativo") {
		t.Fatalf("view after toggle:\n%s", view)
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")})
	if overflow.sets[len(overflow.sets)-1] {
		t.Fatal("second toggle must turn it off")
	}
}

func TestNativeOverflowToggleHiddenInNativeMode(t *testing.T) {
	overflow := &fakeOverflowConfig{}
	m := openWithOverflow(t, false, overflow)
	if strings.Contains(m.viewDelegationMode(), "esperar en cola") {
		t.Fatal("native mode has no external slots to overflow from")
	}
	_ = press(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")})
	if len(overflow.sets) != 0 {
		t.Fatal("the toggle must be inert in native mode")
	}
}
