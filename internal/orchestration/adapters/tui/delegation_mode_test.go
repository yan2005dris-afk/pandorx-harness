package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type delegationModeConfig struct {
	*stubConfig
	enabled bool
	getErr  error
	setErrs []error
	sets    []bool
}

func (c *delegationModeConfig) GetMultiProviderDelegation(context.Context) (bool, error) {
	return c.enabled, c.getErr
}

func (c *delegationModeConfig) SetMultiProviderDelegation(_ context.Context, enabled bool) error {
	c.sets = append(c.sets, enabled)
	if len(c.setErrs) > 0 {
		err := c.setErrs[0]
		c.setErrs = c.setErrs[1:]
		if err != nil {
			return err
		}
	}
	c.enabled = enabled
	return nil
}

type delegationModeAuth struct {
	allowed   bool
	decided   bool
	getErr    error
	decideErr error
	decisions []bool
	reason    string
	source    string
}

func (a *delegationModeAuth) InForce(context.Context) (bool, string, bool, error) {
	return a.allowed, "", a.decided, a.getErr
}

func (a *delegationModeAuth) Decide(_ context.Context, allowed bool, reason, source string) error {
	a.decisions = append(a.decisions, allowed)
	a.reason, a.source = reason, source
	if a.decideErr != nil {
		return a.decideErr
	}
	a.allowed, a.decided = allowed, true
	return nil
}

func openDelegationMode(t *testing.T, config *delegationModeConfig, auth *delegationModeAuth) Model {
	t.Helper()
	m := New(nil)
	m.Config, m.Auth = config, auth
	m.Menu.Picker.Cursor = menuDelegationMode
	updated, load := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if load == nil {
		t.Fatal("opening delegation mode did not return a load command")
	}
	updated, _ = m.Update(load())
	return updated.(Model)
}

func TestDelegationModeLoadsBothSavedDecisions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		allowed bool
		decided bool
		cursor  int
	}{
		{name: "enabled and authorized", enabled: true, allowed: true, decided: true, cursor: delegationModeMultiProvider},
		{name: "native mode", enabled: false, allowed: false, decided: true, cursor: delegationModeSingleProvider},
		{name: "authorization denied despite enabled mode", enabled: true, allowed: false, decided: true, cursor: delegationModeSingleProvider},
		{name: "authorization not yet decided", enabled: true, cursor: delegationModeSingleProvider},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := &delegationModeConfig{stubConfig: &stubConfig{}, enabled: tc.enabled}
			auth := &delegationModeAuth{allowed: tc.allowed, decided: tc.decided}
			m := openDelegationMode(t, config, auth)
			if m.DelegationMode.Choice.Cursor != tc.cursor {
				t.Fatalf("cursor = %d, want %d", m.DelegationMode.Choice.Cursor, tc.cursor)
			}
			if m.SingleProvider == tc.enabled || m.State.MultiProvider != tc.enabled {
				t.Fatalf("mode state = single:%v multi:%v, want single:%v multi:%v", m.SingleProvider, m.State.MultiProvider, !tc.enabled, tc.enabled)
			}
			if m.State.Decided != tc.decided || m.State.Delegated != tc.allowed {
				t.Fatalf("authorization state = decided:%v allowed:%v, want decided:%v allowed:%v", m.State.Decided, m.State.Delegated, tc.decided, tc.allowed)
			}
			view := strings.Join(strings.Fields(m.viewDelegationMode()), " ")
			if !strings.Contains(view, "Delegacion multi-provider (servidor MCP de pandorx)") || !strings.Contains(view, "Subagentes nativos (un solo proveedor)") {
				t.Fatal("the screen does not show both delegation options")
			}
		})
	}
}

func TestDelegationModePersistsBothDecisions(t *testing.T) {
	for _, tc := range []struct {
		name          string
		initialMode   bool
		initialAuth   bool
		initialDecide bool
		selected      bool
		cursor        int
	}{
		{name: "multi-provider", initialMode: false, selected: true, cursor: delegationModeSingleProvider},
		{name: "native subagents", initialMode: true, initialAuth: true, initialDecide: true, selected: false, cursor: delegationModeMultiProvider},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := &delegationModeConfig{stubConfig: &stubConfig{}, enabled: tc.initialMode}
			auth := &delegationModeAuth{allowed: tc.initialAuth, decided: tc.initialDecide}
			m := openDelegationMode(t, config, auth)
			if m.DelegationMode.Choice.Cursor != tc.cursor {
				t.Fatalf("initial cursor = %d, want %d", m.DelegationMode.Choice.Cursor, tc.cursor)
			}
			if tc.selected && m.DelegationMode.Choice.Cursor != delegationModeMultiProvider || !tc.selected && m.DelegationMode.Choice.Cursor != delegationModeSingleProvider {
				key := tea.KeyDown
				if tc.selected {
					key = tea.KeyUp
				}
				updated, _ := m.Update(tea.KeyMsg{Type: key})
				m = updated.(Model)
			}
			updated, save := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m = updated.(Model)
			if save == nil {
				t.Fatal("confirming the selection did not return a persistence command")
			}
			updated, _ = m.Update(save())
			m = updated.(Model)
			if config.enabled != tc.selected || auth.allowed != tc.selected || !auth.decided {
				t.Fatalf("saved state = mode:%v allowed:%v decided:%v, want %v/%v/true", config.enabled, auth.allowed, auth.decided, tc.selected, tc.selected)
			}
			if len(config.sets) != 1 || config.sets[0] != tc.selected || len(auth.decisions) != 1 || auth.decisions[0] != tc.selected {
				t.Fatalf("writes config=%v auth=%v, want one write to each with %v", config.sets, auth.decisions, tc.selected)
			}
			if auth.reason != "configurado en setup de pandorx" || auth.source != "the setup" {
				t.Fatalf("authorization provenance = %q/%q", auth.reason, auth.source)
			}
			if m.SingleProvider == tc.selected || m.State.MultiProvider != tc.selected || m.State.Delegated != tc.selected || !m.State.Decided || m.Screen != ScreenMenu {
				t.Fatalf("model state was not synchronized after save: %+v", m)
			}
		})
	}
}

func TestDelegationModeEscDoesNotWrite(t *testing.T) {
	config := &delegationModeConfig{stubConfig: &stubConfig{}, enabled: true}
	auth := &delegationModeAuth{allowed: true, decided: true}
	m := openDelegationMode(t, config, auth)
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if len(config.sets) != 0 || len(auth.decisions) != 0 || m.Screen != ScreenMenu {
		t.Fatal("Esc wrote delegation settings or failed to return to the menu")
	}
}

func TestDelegationModeWriteFailuresStayOnScreenAndRestoreConfiguration(t *testing.T) {
	t.Run("configuration failure prevents authorization write", func(t *testing.T) {
		writeErr := errors.New("configuration write failed")
		config := &delegationModeConfig{stubConfig: &stubConfig{}, enabled: true, setErrs: []error{writeErr}}
		auth := &delegationModeAuth{allowed: true, decided: true}
		m := openDelegationMode(t, config, auth)
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = updated.(Model)
		updated, save := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = updated.(Model)
		updated, _ = m.Update(save())
		m = updated.(Model)
		if m.Screen != ScreenDelegationMode || !errors.Is(m.DelegationMode.Err, writeErr) || len(auth.decisions) != 0 || config.enabled != true {
			t.Fatalf("config write failure was not contained: screen=%v err=%v config=%v auth=%v", m.Screen, m.DelegationMode.Err, config.enabled, auth.decisions)
		}
	})

	t.Run("authorization failure restores previous mode", func(t *testing.T) {
		authErr := errors.New("authorization write failed")
		config := &delegationModeConfig{stubConfig: &stubConfig{}, enabled: true}
		auth := &delegationModeAuth{allowed: true, decided: true, decideErr: authErr}
		m := openDelegationMode(t, config, auth)
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = updated.(Model)
		updated, save := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = updated.(Model)
		updated, _ = m.Update(save())
		m = updated.(Model)
		if m.Screen != ScreenDelegationMode || !errors.Is(m.DelegationMode.Err, authErr) {
			t.Fatalf("authorization failure was not shown on screen: screen=%v err=%v", m.Screen, m.DelegationMode.Err)
		}
		if !config.enabled || len(config.sets) != 2 || config.sets[0] || !config.sets[1] {
			t.Fatalf("configuration was not restored: mode=%v writes=%v", config.enabled, config.sets)
		}
		if m.State.MultiProvider != true || m.State.Delegated != true || m.SingleProvider {
			t.Fatal("model state changed despite the failed authorization write")
		}
	})

	t.Run("failed rollback is included in the error", func(t *testing.T) {
		authErr := errors.New("authorization write failed")
		rollbackErr := errors.New("configuration rollback failed")
		config := &delegationModeConfig{stubConfig: &stubConfig{}, enabled: true, setErrs: []error{nil, rollbackErr}}
		auth := &delegationModeAuth{allowed: true, decided: true, decideErr: authErr}
		m := openDelegationMode(t, config, auth)
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = updated.(Model)
		updated, save := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = updated.(Model)
		updated, _ = m.Update(save())
		m = updated.(Model)
		if !errors.Is(m.DelegationMode.Err, authErr) || !errors.Is(m.DelegationMode.Err, rollbackErr) {
			t.Fatalf("error = %v, want authorization and rollback failures", m.DelegationMode.Err)
		}
	})
}

func TestDelegationModeLoadFailureStaysOnScreen(t *testing.T) {
	readErr := errors.New("authorization read failed")
	config := &delegationModeConfig{stubConfig: &stubConfig{}, enabled: true}
	auth := &delegationModeAuth{getErr: readErr}
	m := openDelegationMode(t, config, auth)
	if m.Screen != ScreenDelegationMode || !errors.Is(m.DelegationMode.Err, readErr) {
		t.Fatalf("load error was not shown on the screen: screen=%v err=%v", m.Screen, m.DelegationMode.Err)
	}
}
