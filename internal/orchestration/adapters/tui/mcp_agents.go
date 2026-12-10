package tui

import (
	"context"
	"fmt"
	"slices"

	tea "github.com/charmbracelet/bubbletea"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

type MCPAgentAssigner interface {
	AssignAgentMCP(context.Context, agents.AgentID, []string) error
}

type MCPAgents struct {
	agents    []agents.AgentID
	active    map[agents.AgentID]int
	targets   agents.ManifestTargets
	servers   []governance.MCPServer
	statuses  map[string]provisioner.ToolStatus
	checklist Checklist
	current   agents.AgentID
	cursor    int
	offset    int
	loaded    bool
	dirty     bool
	warned    bool
	busy      bool
	status    string
}

type mcpAgentsLoadedMsg struct {
	state MCPAgents
	err   error
}

type mcpAgentSavedMsg struct {
	ids []string
	err error
}

type mcpAgentInstalledMsg struct {
	statuses map[string]provisioner.ToolStatus
	err      error
}

func (m Model) openMCPAgents() (tea.Model, tea.Cmd) {
	m.pushScreen(ScreenMCPAgents)
	m.MCPAgents = MCPAgents{}
	return m, func() tea.Msg {
		ctx := context.Background()
		loader, ok := m.Manifest.(TargetsLoader)
		if !ok || m.Capabilities == nil || m.Detect == nil {
			return mcpAgentsLoadedMsg{err: fmt.Errorf("la configuración de agentes no está disponible")}
		}
		targets, err := loader.LoadTargets(ctx)
		if err != nil {
			return mcpAgentsLoadedMsg{err: err}
		}
		detected, err := m.Detect.Detect(ctx, nil)
		if err != nil {
			return mcpAgentsLoadedMsg{err: err}
		}
		if err := m.Capabilities.SeedMCPServers(ctx); err != nil {
			return mcpAgentsLoadedMsg{err: err}
		}
		servers, err := m.Capabilities.ListMCPServers(ctx)
		if err != nil {
			return mcpAgentsLoadedMsg{err: err}
		}
		state := MCPAgents{loaded: true, servers: servers, targets: targets, statuses: mcpInstallStatuses(servers), active: map[agents.AgentID]int{}}
		for _, agent := range detected {
			if agent.Status == agents.AgentStatusInstalled {
				state.agents = append(state.agents, agent.ID)
			}
		}
		if reader, ok := m.Manifest.(interface {
			Read(context.Context) (agents.Manifest, bool, error)
		}); ok {
			manifest, _, err := reader.Read(ctx)
			if err != nil {
				return mcpAgentsLoadedMsg{err: err}
			}
			for id, record := range manifest.Global.Published {
				seen := map[string]bool{}
				for _, server := range record.MCPServers {
					seen[server.ID] = true
				}
				state.active[id] = len(seen)
			}
		}
		return mcpAgentsLoadedMsg{state: state}
	}
}

func mcpInstallStatuses(servers []governance.MCPServer) map[string]provisioner.ToolStatus {
	statuses := make(map[string]provisioner.ToolStatus, len(servers))
	for _, status := range provisioner.NewService(&capturingCommandRunner{}).CheckStatus(context.Background(), servers, nil) {
		statuses[status.ID] = status
	}
	return statuses
}

func (m Model) updateMCPAgents(msg tea.Msg) (tea.Model, tea.Cmd) {
	state := &m.MCPAgents
	switch msg := msg.(type) {
	case mcpAgentsLoadedMsg:
		m.MCPAgents = msg.state
		if msg.err != nil {
			m.MCPAgents.status = errorText(msg.err.Error())
		}
		return m, nil
	case mcpAgentSavedMsg:
		state.busy = false
		if msg.err != nil {
			state.status = errorText(msg.err.Error())
			return m, nil
		}
		if state.targets.AgentMCPServers == nil {
			state.targets.AgentMCPServers = map[agents.AgentID][]string{}
		}
		state.targets.AgentMCPServers[state.current] = msg.ids
		state.active[state.current] = len(msg.ids)
		state.dirty = false
		state.warned = false
		state.status = success("Asignaciones guardadas")
		return m, nil
	case mcpAgentInstalledMsg:
		state.busy = false
		state.statuses = msg.statuses
		if msg.err != nil {
			state.status = errorText(msg.err.Error())
		} else {
			state.status = success("Instalación completada")
		}
		return m, nil
	case tea.KeyMsg:
		if state.busy {
			return m, nil
		}
		switch msg.String() {
		case "esc":
			switch {
			case state.current == "":
				m.popScreen()
			case state.dirty && !state.warned:
				state.warned = true
				state.status = hint("Cambios sin guardar. Pulsa Esc otra vez para descartar o Enter para guardar.")
			default:
				state.current, state.status = "", ""
				state.dirty, state.warned = false, false
			}
			return m, nil
		case "up", "k", "down", "j":
			move := 1
			if msg.String() == "up" || msg.String() == "k" {
				move = -1
			}
			if state.current == "" {
				state.cursor = max(0, min(state.cursor+move, len(state.agents)-1))
				state.offset, _, _ = window(state.cursor, state.offset, len(state.agents), m.visibleRows())
			} else {
				state.checklist.moveCursor(move)
				state.offset, _, _ = window(state.checklist.Cursor, state.offset, len(state.servers), m.visibleRows())
			}
		case "enter":
			if state.current == "" && state.cursor < len(state.agents) {
				state.current = state.agents[state.cursor]
				selected := map[string]bool{}
				for _, id := range state.targets.MCPServersForAgent(state.current) {
					selected[id] = true
				}
				state.checklist = Checklist{Selected: selected}
				for _, server := range state.servers {
					state.checklist.IDs = append(state.checklist.IDs, server.ID)
				}
				state.offset = 0
			} else if state.current != "" && state.dirty && m.MCPAssigner != nil {
				selection := state.selected()
				id, assigner := state.current, m.MCPAssigner
				state.busy = true
				state.status = hint("Guardando asignaciones...")
				return m, func() tea.Msg {
					err := assigner.AssignAgentMCP(context.Background(), id, selection)
					return mcpAgentSavedMsg{ids: selection, err: err}
				}
			}
		case " ", "space":
			if state.current != "" && len(state.checklist.IDs) != 0 {
				state.checklist.toggle()
				state.dirty = !slices.Equal(state.selected(), state.targets.MCPServersForAgent(state.current))
				state.status = ""
			}
		case "i":
			if state.current != "" && state.checklist.Cursor < len(state.servers) {
				server := state.servers[state.checklist.Cursor]
				if state.statuses[server.ID].Status == provisioner.StatusMissing && server.InstallCommand != "" {
					state.busy = true
					state.status = hint("Instalando " + server.ID + "...")
					return m, func() tea.Msg {
						svc := provisioner.NewService(&capturingCommandRunner{})
						err := svc.InstallTool(context.Background(), server.ID, state.servers, nil)
						return mcpAgentInstalledMsg{statuses: mcpInstallStatuses(state.servers), err: err}
					}
				}
			}
		}
		state.warned = false
	}
	return m, nil
}

func (s MCPAgents) selected() []string {
	var ids []string
	// Retain assignments missing from the current catalog so editing another
	// server never silently drops an existing assignment.
	for _, id := range s.targets.MCPServersForAgent(s.current) {
		if s.checklist.Selected[id] {
			ids = append(ids, id)
		}
	}
	for _, id := range s.checklist.IDs {
		if s.checklist.Selected[id] && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (m Model) viewMCPAgents() string {
	s := m.MCPAgents
	lines := []string{title("pandorx - servidores MCP por agente"), ""}
	if !s.loaded && s.status == "" {
		return join(append(lines, body("Cargando agentes y servidores MCP..."))...)
	}
	if s.current == "" {
		if s.loaded && len(s.agents) == 0 {
			lines = append(lines, body("No se detectaron agentes instalados."))
		}
		_, start, end := window(s.cursor, s.offset, len(s.agents), m.visibleRows())
		for i := start; i < end; i++ {
			id := s.agents[i]
			line := fmt.Sprintf("%s  ·  %d servidores activos", id, s.active[id])
			if i == s.cursor {
				line = cursorRowStyle.Render("> " + line)
			}
			lines = append(lines, line)
		}
		lines = append(lines, "", keyFooter("[Enter]", "elegir agente", "[Esc]", "volver"))
	} else {
		lines = append(lines, body("Servidores MCP de "+string(s.current)))
		_, start, end := window(s.checklist.Cursor, s.offset, len(s.servers), m.visibleRows())
		for i := start; i < end; i++ {
			server := s.servers[i]
			line := capabilityLine(server.ID, false, s.checklist.Selected[server.ID]) + " " + installBadge(s.statuses[server.ID], false)
			if i == s.checklist.Cursor {
				line = cursorRowStyle.Render("> " + line)
			}
			lines = append(lines, line)
		}
		lines = append(lines, "", keyFooter("[Space]", "asignar", "[i]", "instalar", "[Enter]", "guardar", "[Esc]", "volver"))
	}
	return join(append(lines, s.status)...)
}
