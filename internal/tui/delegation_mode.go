package tui

import (
	"context"
	"errors"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	delegationModeMultiProvider = iota
	delegationModeSingleProvider
)

// NativeOverflowConfigurator reads and writes whether, in multi-provider mode,
// a delegation that finds every external slot busy runs as a native subagent.
type NativeOverflowConfigurator interface {
	NativeOverflowAllowed(ctx context.Context) (bool, error)
	SetNativeOverflow(ctx context.Context, allowed bool) error
}

type DelegationMode struct {
	// Overflow is the saved native overflow decision of the project.
	Overflow      bool
	Choice        Picker
	Err           error
	MultiProvider bool
	Allowed       bool
	Decided       bool
}

func newDelegationMode() DelegationMode {
	return DelegationMode{Choice: Picker{
		Options: []string{
			"Delegacion multi-provider (servidor MCP de pandorx)",
			"Subagentes nativos (un solo proveedor)",
		},
		Cursor: delegationModeSingleProvider,
	}}
}

type delegationModeMsg struct {
	overflow bool
	enabled  bool
	allowed  bool
	decided  bool
	err      error
}

type delegationModeSavedMsg struct {
	enabled bool
	err     error
}

type nativeOverflowSavedMsg struct {
	allowed bool
	err     error
}

func (m Model) saveNativeOverflowCmd(allowed bool) tea.Cmd {
	config := m.NativeOverflowConfig
	return func() tea.Msg {
		if err := config.SetNativeOverflow(context.Background(), allowed); err != nil {
			return nativeOverflowSavedMsg{err: fmt.Errorf("save native overflow: %w", err)}
		}
		return nativeOverflowSavedMsg{allowed: allowed}
	}
}

func (m Model) delegationModeCmd() tea.Cmd {
	config := m.Config
	auth := m.Auth
	overflowCfg := m.NativeOverflowConfig
	return func() tea.Msg {
		if config == nil {
			return delegationModeMsg{err: fmt.Errorf("the configuration of the machine is not available")}
		}
		enabled, err := config.GetMultiProviderDelegation(context.Background())
		if err != nil {
			return delegationModeMsg{err: fmt.Errorf("read delegation mode: %w", err)}
		}
		if auth == nil {
			return delegationModeMsg{err: fmt.Errorf("the delegation authorization is not available")}
		}
		allowed, _, decided, err := auth.InForce(context.Background())
		if err != nil {
			return delegationModeMsg{err: fmt.Errorf("read delegation authorization: %w", err)}
		}
		overflow := false
		if overflowCfg != nil {
			if v, err := overflowCfg.NativeOverflowAllowed(context.Background()); err == nil {
				overflow = v
			}
		}
		return delegationModeMsg{enabled: enabled, allowed: allowed, decided: decided, overflow: overflow}
	}
}

func (m Model) saveDelegationModeCmd(enabled bool) tea.Cmd {
	config := m.Config
	auth := m.Auth
	return func() tea.Msg {
		if config == nil {
			return delegationModeSavedMsg{err: fmt.Errorf("the configuration of the machine is not available")}
		}
		if auth == nil {
			return delegationModeSavedMsg{err: fmt.Errorf("the delegation authorization is not available")}
		}
		ctx := context.Background()
		previous, err := config.GetMultiProviderDelegation(ctx)
		if err != nil {
			return delegationModeSavedMsg{err: fmt.Errorf("read previous delegation mode: %w", err)}
		}
		if err := config.SetMultiProviderDelegation(ctx, enabled); err != nil {
			return delegationModeSavedMsg{err: fmt.Errorf("save delegation mode: %w", err)}
		}
		if err := auth.Decide(ctx, enabled, "configurado en setup de pandorx", "the setup"); err != nil {
			if rollbackErr := config.SetMultiProviderDelegation(ctx, previous); rollbackErr != nil {
				return delegationModeSavedMsg{err: errors.Join(
					fmt.Errorf("save delegation authorization: %w", err),
					fmt.Errorf("restore previous delegation mode: %w", rollbackErr),
				)}
			}
			return delegationModeSavedMsg{err: fmt.Errorf("save delegation authorization: %w", err)}
		}
		return delegationModeSavedMsg{enabled: enabled}
	}
}

func (m Model) updateDelegationMode(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case delegationModeMsg:
		m.DelegationMode.Err = msg.err
		if msg.err != nil {
			return m, nil
		}
		m.DelegationMode.MultiProvider = msg.enabled
		m.DelegationMode.Allowed = msg.allowed
		m.DelegationMode.Decided = msg.decided
		m.DelegationMode.Overflow = msg.overflow
		if msg.enabled && msg.allowed && msg.decided {
			m.DelegationMode.Choice.Cursor = delegationModeMultiProvider
		} else {
			m.DelegationMode.Choice.Cursor = delegationModeSingleProvider
		}
		m.SingleProvider = !msg.enabled
		m.State.MultiProvider = msg.enabled
		m.State.Decided = msg.decided
		m.State.Delegated = msg.allowed
		return m, nil
	case nativeOverflowSavedMsg:
		m.DelegationMode.Err = msg.err
		if msg.err == nil {
			m.DelegationMode.Overflow = msg.allowed
		}
		return m, nil
	case delegationModeSavedMsg:
		if msg.err != nil {
			m.DelegationMode.Err = msg.err
			return m, nil
		}
		m.DelegationMode.Err = nil
		m.DelegationMode.MultiProvider = msg.enabled
		m.DelegationMode.Allowed = msg.enabled
		m.DelegationMode.Decided = true
		m.SingleProvider = !msg.enabled
		m.State.MultiProvider = msg.enabled
		m.State.Delegated = msg.enabled
		m.State.Decided = true
		m.popScreen()
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			m.popScreen()
			m.DelegationMode = newDelegationMode()
			return m, nil
		case "up", "k":
			m.DelegationMode.Choice.Move(-1)
		case "down", "j":
			m.DelegationMode.Choice.Move(1)
		case "enter":
			return m, m.saveDelegationModeCmd(m.DelegationMode.Choice.Cursor == delegationModeMultiProvider)
		case "o":
			// Only multi-provider mode has external slots to overflow from.
			if m.NativeOverflowConfig == nil || !m.DelegationMode.MultiProvider {
				return m, nil
			}
			return m, m.saveNativeOverflowCmd(!m.DelegationMode.Overflow)
		case "n":
			if m.NativeAgentsConfig == nil {
				return m, nil
			}
			m.NativeAgents = NativeAgentsScreen{}
			m.pushScreen(ScreenNativeAgents)
			return m, m.loadNativeAgentsCmd()
		}
	}
	return m, nil
}

func (m Model) viewDelegationMode() string {
	w := viewWidth - 4
	if w < 40 {
		w = 40
	}
	mode := "Subagentes nativos"
	if m.DelegationMode.MultiProvider {
		mode = "Multi-provider"
	}
	policy := "sin decidir"
	if m.DelegationMode.Decided {
		policy = "denegada"
		if m.DelegationMode.Allowed {
			policy = "autorizada"
		}
	}
	lines := []string{
		title("pandorx - modo de delegación"), "",
		bodyStyle.Width(w - 2).Render("El modo elegido también configura la autorización de delegación."),
		"",
		panelStyle.Width(w).Render(m.DelegationMode.Choice.View()),
		"",
		body("Modo guardado: " + mode),
		body("Autorización guardada: " + policy),
	}
	if m.NativeOverflowConfig != nil && m.DelegationMode.MultiProvider {
		overflow := "esperar en cola"
		if m.DelegationMode.Overflow {
			overflow = "usar el subagente nativo del anfitrión"
		}
		lines = append(lines, body("Si las externas están todas ocupadas: "+overflow))
	}
	if m.DelegationMode.Err != nil {
		lines = append(lines, "", errorText(m.DelegationMode.Err.Error()))
	}
	lines = append(lines, "", fmt.Sprintf("%s %s   %s %s   %s %s",
		keyCapStyle.Render("[↑/↓]"), hintStyle.Render("opcion"),
		keyCapStyle.Render("[Enter]"), hintStyle.Render("confirma"),
		keyCapStyle.Render("[Esc]"), hintStyle.Render("atras")))
	if m.NativeOverflowConfig != nil && m.DelegationMode.MultiProvider {
		lines = append(lines, fmt.Sprintf("%s %s", keyCapStyle.Render("[o]"), hintStyle.Render("cambia qué hacer con las externas ocupadas")))
	}
	if m.NativeAgentsConfig != nil {
		lines = append(lines, fmt.Sprintf("%s %s", keyCapStyle.Render("[n]"), hintStyle.Render("agentes nativos por proveedor")))
	}
	return join(lines...)
}
