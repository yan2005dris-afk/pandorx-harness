package tui

import (
	"context"
	"fmt"
	"slices"
	"sort"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// NativeAgentsConfigurator reads and writes which host-native subagent fulfils
// each Pandorx role, and lists the hosts and the subagents each one exposes.
type NativeAgentsConfigurator interface {
	NativeAgents(ctx context.Context) (map[string]map[string]string, error)
	SetNativeAgent(ctx context.Context, host, role, agent string) error
	NativeAgentHosts() []string
	NativeAgentChoices(host string) []string
}

type nativeAgentRow struct{ host, role, agent string }

// NativeAgentsScreen assigns a native subagent to each role of each host.
type NativeAgentsScreen struct {
	rows   []nativeAgentRow
	cursor int
	err    error
}

type nativeAgentsLoadedMsg struct {
	saved map[string]map[string]string
	err   error
}

func (m Model) loadNativeAgentsCmd() tea.Cmd {
	config := m.NativeAgentsConfig
	return func() tea.Msg {
		saved, err := config.NativeAgents(context.Background())
		return nativeAgentsLoadedMsg{saved: saved, err: err}
	}
}

func (m Model) saveNativeAgentCmd(host, role, agent string) tea.Cmd {
	config := m.NativeAgentsConfig
	return func() tea.Msg {
		stored := agent
		if agent == role {
			stored = "" // the default is no entry: the role's own subagent
		}
		if err := config.SetNativeAgent(context.Background(), host, role, stored); err != nil {
			return nativeAgentsLoadedMsg{err: fmt.Errorf("save native agent: %w", err)}
		}
		saved, err := config.NativeAgents(context.Background())
		return nativeAgentsLoadedMsg{saved: saved, err: err}
	}
}

// nativeAgentOptions are the values a row cycles through: the role's default
// first, then the subagents the host exposes, then the current value if it is
// none of those (set by hand in config.json).
func (m Model) nativeAgentOptions(row nativeAgentRow) []string {
	options := []string{row.role}
	for _, choice := range m.NativeAgentsConfig.NativeAgentChoices(row.host) {
		if !slices.Contains(options, choice) {
			options = append(options, choice)
		}
	}
	if !slices.Contains(options, row.agent) {
		options = append(options, row.agent)
	}
	return options
}

func (m Model) updateNativeAgents(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case nativeAgentsLoadedMsg:
		m.NativeAgents.err = msg.err
		if msg.err != nil {
			return m, nil
		}
		hosts := slices.Clone(m.NativeAgentsConfig.NativeAgentHosts())
		sort.Strings(hosts)
		cfg := &governance.Config{NativeAgents: msg.saved}
		rows := make([]nativeAgentRow, 0, len(hosts)*len(governance.NativeAgentRoles))
		for _, host := range hosts {
			for _, role := range governance.NativeAgentRoles {
				rows = append(rows, nativeAgentRow{host: host, role: role, agent: cfg.NativeAgentFor(host, role)})
			}
		}
		m.NativeAgents.rows = rows
		m.NativeAgents.cursor = min(m.NativeAgents.cursor, max(len(rows)-1, 0))
		return m, nil
	case tea.KeyMsg:
		s := &m.NativeAgents
		switch msg.String() {
		case "esc":
			m.popScreen()
			return m, nil
		case "up", "k":
			s.cursor = max(s.cursor-1, 0)
		case "down", "j":
			s.cursor = min(s.cursor+1, max(len(s.rows)-1, 0))
		case "right", "l", "enter", "left", "h":
			if len(s.rows) == 0 {
				return m, nil
			}
			step := 1
			if k := msg.String(); k == "left" || k == "h" {
				step = -1
			}
			row := s.rows[s.cursor]
			options := m.nativeAgentOptions(row)
			idx := slices.Index(options, row.agent)
			next := options[(idx+step+len(options))%len(options)]
			return m, m.saveNativeAgentCmd(row.host, row.role, next)
		}
	}
	return m, nil
}

func (m Model) viewNativeAgents() string {
	lines := []string{
		title("pandorx - agentes nativos por proveedor"), "",
		body("Qué subagente nativo de cada anfitrión cumple cada rol de Pandorx."),
		body("Por defecto, el subagente que Pandorx publica con el nombre del rol."),
		"",
	}
	lastHost := ""
	for i, row := range m.NativeAgents.rows {
		if row.host != lastHost {
			lines = append(lines, body(row.host))
			lastHost = row.host
		}
		marker := "  "
		if i == m.NativeAgents.cursor {
			marker = "> "
		}
		value := row.agent
		if value == row.role {
			value += " (por defecto)"
		}
		lines = append(lines, fmt.Sprintf("  %s%-13s → %s", marker, row.role, value))
	}
	if m.NativeAgents.err != nil {
		lines = append(lines, "", errorText(m.NativeAgents.err.Error()))
	}
	lines = append(lines, "", fmt.Sprintf("%s %s   %s %s   %s %s",
		keyCapStyle.Render("[↑/↓]"), hintStyle.Render("rol"),
		keyCapStyle.Render("[←/→]"), hintStyle.Render("cambia agente"),
		keyCapStyle.Render("[Esc]"), hintStyle.Render("atras")))
	return join(lines...)
}
