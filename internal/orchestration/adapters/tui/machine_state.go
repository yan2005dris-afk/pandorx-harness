package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// MachineState is what the machine already has.
//
// A setup that does not look before it writes asks the person to remember
// what they already did. The menu shows the state so that the choice is an
// informed one: the setup is not a form to fill, it is a machine to look at.
type MachineState struct {
	// Credentials are the providers whose credential is stored.
	Credentials []string

	// Delegated says whether the delegation is authorized.
	Delegated bool

	// Decided says whether anybody decided about the delegation at all.
	// An absent decision is not a denial: it is a decision nobody took.
	Decided bool

	// Roles is the number of roles the catalog holds.
	Roles int
	// MultiProvider is the saved delegation transport selection.
	MultiProvider bool
}

// machineStateMsg carries the state of the machine to the model.
type machineStateMsg struct {
	state MachineState
	err   error
}

// machineStateCmd asks the machine what it already has.
//
// It runs in a command and not in the update: it opens the configuration of
// the machine and the catalog of the machine, and a screen that blocks the
// terminal while it reads them is a screen that looks frozen.
func (m Model) machineStateCmd() tea.Cmd {
	config := m.Config
	catalog := m.Catalog
	auth := m.Auth
	return func() tea.Msg {
		state := MachineState{MultiProvider: true}
		if config != nil {
			for _, provider := range credentialProviders {
				key, err := config.GetAPIKey(context.Background(), provider)
				if err != nil {
					return machineStateMsg{err: err}
				}
				if key != "" {
					state.Credentials = append(state.Credentials, provider)
				}
			}
			multiProvider, err := config.GetMultiProviderDelegation(context.Background())
			if err != nil {
				return machineStateMsg{err: err}
			}
			state.MultiProvider = multiProvider
		}
		if catalog != nil {
			roles, err := catalog.List(context.Background())
			if err != nil {
				return machineStateMsg{err: err}
			}
			state.Roles = len(roles)
		}
		if auth != nil {
			allowed, _, decided, err := auth.InForce(context.Background())
			if err != nil {
				return machineStateMsg{err: err}
			}
			state.Delegated = allowed
			state.Decided = decided
		}
		return machineStateMsg{state: state}
	}
}

// updateMachineState handles the answer of the machine.
func (m Model) updateMachineState(msg machineStateMsg) (tea.Model, tea.Cmd) {
	m.State = msg.state
	m.StateErr = msg.err
	if msg.err == nil {
		m.SingleProvider = !msg.state.MultiProvider
	}
	return m, nil
}

// viewState renders what the machine already has.
//
// A line that says nothing is a line that wastes the reader's attention: the
// state is shown only when there is something to say.
func (m Model) viewState() string {
	lines := make([]string, 0, 3)
	if len(m.State.Credentials) > 0 {
		lines = append(lines, body("credenciales: "+joinList(m.State.Credentials)))
	}
	if m.State.MultiProvider {
		lines = append(lines, body("modo de delegacion: multi-provider"))
	} else {
		lines = append(lines, body("modo de delegacion: subagentes nativos"))
	}
	if m.State.Roles > 0 {
		lines = append(lines, body(fmt.Sprintf("roles: %d en el catalogo", m.State.Roles)))
	}
	switch {
	case m.State.Delegated:
		lines = append(lines, body("delegacion: autorizada"))
	case m.State.Decided:
		lines = append(lines, body("delegacion: denegada"))
	default:
		lines = append(lines, body("delegacion: sin decidir"))
	}
	if len(lines) == 0 {
		return ""
	}

	return subtlePanelStyle.Width(panelWidth(m.Width)).Render(strings.Join(lines, "\n"))
}
