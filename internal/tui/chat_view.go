package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// defaultTerminalHeight is the height the layout assumes before the
// terminal has reported its own size.
const defaultTerminalHeight = 24

// chatLayout returns the width of the conversation column and of the
// execution monitor.
func (m Model) chatLayout() (chatWidth, monitorWidth int) {
	totalWidth := viewWidth
	if totalWidth < 60 {
		totalWidth = 80
	}
	monitorWidth = 28
	if totalWidth > 90 {
		monitorWidth = 32
	}
	chatWidth = totalWidth - monitorWidth - 4
	if chatWidth < 30 {
		chatWidth = 30
	}
	return chatWidth, monitorWidth
}

// chatChromeRows is the number of rows the chat screen spends outside the
// two columns: the title, the two gaps, the input bar with its border and
// the line of keys. It is measured and not assumed, because a line that
// wraps costs a row the conversation does not have.
func (m Model) chatChromeRows() int {
	rows := lipgloss.Height(title("pandorx — Orquestador Gobernado"))
	rows += 2 // the two gaps around the columns
	rows += lipgloss.Height(m.chatFooterBox())
	rows += lipgloss.Height(m.chatKeysHint())
	return rows
}

// contentRows is the number of rows the conversation and the execution
// monitor may use together. The rest of the screen is the chrome: a layout
// that does not fit the terminal cuts the input bar, and a person who
// cannot type is a person who cannot work.
func (m Model) contentRows() int {
	height := m.Height
	if height <= 0 {
		height = defaultTerminalHeight
	}
	rows := height - m.chatChromeRows()
	if rows < 8 {
		rows = 8
	}
	return rows
}

// chatFooterBox renders the input bar at the bottom of the chat screen.
func (m Model) chatFooterBox() string {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("6")).
		Padding(0, 1).
		Width(viewWidth - 2).
		Render(m.Chat.Input.View())
}

// chatKeysHint renders the line of keys the chat screen listens to.
func (m Model) chatKeysHint() string {
	tabHint := "[Tab] Live Feed"
	if m.Chat.SideTab == SidePanelLiveFeed {
		tabHint = "[Tab] Monitor Kanban"
	}
	return hint("enter enviar  esc volver  " + tabHint + "  comandos: !clear, /planner, /proveedores, /modelos, /mcp, /skills, /detectar")
}

// chatViewport renders the conversation into the lines the viewport shows,
// and returns them with the number of visible rows and the highest offset
// the viewport can reach.
func (m Model) chatViewport(rows int) (rendered []string, visible, maxScroll int) {
	chatWidth, _ := m.chatLayout()
	for _, msg := range m.Chat.Messages {
		if msg.Role == "user" {
			rendered = append(rendered, "> "+bold(msg.Content))
		} else {
			rendered = append(rendered, strings.Split(bodyStyle.Width(chatWidth-4).Render(msg.Content), "\n")...)
		}
		rendered = append(rendered, "")
	}

	visible = rows - 2
	if visible < 1 {
		visible = 1
	}
	maxScroll = len(rendered) - visible
	if maxScroll < 0 {
		maxScroll = 0
	}
	return rendered, visible, maxScroll
}

// clampChatScroll keeps the offset inside the viewport. The clamp lives in
// the model and not in the view: a view that clamps what it draws leaves
// the model holding an offset that no longer means anything, and the next
// key press moves nothing at all.
func (m *Model) clampChatScroll() {
	_, _, maxScroll := m.chatViewport(m.contentRows())
	if m.Chat.Scroll > maxScroll {
		m.Chat.Scroll = maxScroll
	}
	if m.Chat.Scroll < 0 {
		m.Chat.Scroll = 0
	}
}

// renderChat renders the conversation into a box that fits the rows it has.
// A long message wraps and takes more rows than it asked for, so the window
// shrinks until the box fits: the conversation is always readable and the
// input bar is never pushed off the screen.
func (m Model) renderChat(style lipgloss.Style, rows int) (string, int) {
	header := subtitle("Conversación (pgup/pgdown scroll)")
	if len(m.Chat.Messages) == 0 {
		lines := []string{header, hint("(No hay mensajes. Escribe 'hola', comandos !clear, /modelos o un REQ)")}
		return style.Render(strings.Join(lines, "\n")), 0
	}

	rendered, visible, maxScroll := m.chatViewport(rows)
	for {
		// The conversation follows the last message until the person
		// scrolls up and decides to read the past.
		scroll := m.Chat.Scroll
		if m.Chat.ScrollToBottom {
			scroll = maxScroll
		}
		if scroll > maxScroll {
			scroll = maxScroll
		}
		if scroll < 0 {
			scroll = 0
		}

		lines := []string{header}
		start := scroll
		end := start + visible
		if end > len(rendered) {
			end = len(rendered)
		}
		if start < len(rendered) {
			lines = append(lines, rendered[start:end]...)
		}
		if maxScroll > 0 {
			lines = append(lines, hint(fmt.Sprintf("--- scroll [%d/%d] (usa flechas Arriba/Abajo o PgUp/PgDn) ---", scroll, maxScroll)))
		}

		box := style.Render(strings.Join(lines, "\n"))
		if lipgloss.Height(box) <= rows || visible <= 1 {
			return box, maxScroll
		}
		visible--
		maxScroll = len(rendered) - visible
		if maxScroll < 0 {
			maxScroll = 0
		}
	}
}

// monitorBlocks renders the execution monitor. The blocks are ranked by
// what they cost to lose: the state of the roles is essential, the detail
// and the agent are what a short terminal gives up.
func (m Model) monitorBlocks(keepRank, monitorWidth int) []string {
	type block struct {
		lines []string
		rank  int // 1 essential, 2 detail, 3 agent, 4 spacer
	}
	var blocks []block
	add := func(rank int, lines ...string) {
		blocks = append(blocks, block{lines: lines, rank: rank})
	}

	add(1, subtitle("Monitor de Ejecución (Kanban)"))
	add(4, "")

	for _, step := range m.Chat.Steps {
		var icon string
		var badge string
		switch step.Status {
		case "completed":
			icon = "[✓]"
			badge = success("HECHO")
		case "running":
			icon = "[⟳]"
			badge = bold("EN PROCESO")
		case "failed":
			icon = "[✗]"
			badge = errorText("FALLO")
		case "awaiting":
			icon = "[…]"
			badge = bold("ESPERANDO")
		default:
			icon = "[·]"
			badge = hint("PENDIENTE")
		}

		add(1, fmt.Sprintf("%s %s %s", icon, bold(step.Role), badge))
		if step.Agent != "" {
			add(3, "   "+hint(step.Agent))
		}
		if step.Details != "" {
			add(2, "   "+success("▸ "+step.Details))
		}
		add(4, "")
	}

	add(1, hint("Estado:"))
	add(1, strings.Split(hintStyle.Width(monitorWidth-2).Render(m.Chat.StatusMsg), "\n")...)

	var out []string
	for _, b := range blocks {
		if b.rank <= keepRank {
			out = append(out, b.lines...)
		}
	}
	return out
}

// renderMonitor renders the execution monitor into a box that fits the rows
// it has.
func (m Model) renderMonitor(style lipgloss.Style, rows, monitorWidth int) string {
	for keepRank := 4; keepRank >= 1; keepRank-- {
		box := style.Render(strings.Join(m.monitorBlocks(keepRank, monitorWidth), "\n"))
		if lipgloss.Height(box) <= rows {
			return box
		}
	}
	return style.Render(strings.Join(m.monitorBlocks(1, monitorWidth), "\n"))
}

// renderLiveFeed renders trailing output lines streamed by active agents.
func (m Model) renderLiveFeed(style lipgloss.Style, rows, monitorWidth int) string {
	role := m.Chat.LiveRole
	if role == "" {
		for _, s := range m.Chat.Steps {
			if s.Status == "running" {
				role = s.Role
				break
			}
		}
	}
	headerTitle := "Live Feed (Streaming)"
	if role != "" {
		headerTitle = fmt.Sprintf("Live Feed: %s", role)
	}

	lines := []string{
		subtitle(headerTitle),
		"",
	}
	if len(m.Chat.LiveLines) == 0 {
		lines = append(lines, hint("(Sin salida de agente activa)"))
		lines = append(lines, hint("Las llamadas de herramientas y trazas aparecerán aquí en tiempo real."))
	} else {
		visibleCount := rows - 3
		if visibleCount < 1 {
			visibleCount = 1
		}
		start := len(m.Chat.LiveLines) - visibleCount
		if start < 0 {
			start = 0
		}
		feedLines := m.Chat.LiveLines[start:]
		for _, l := range feedLines {
			lines = append(lines, strings.Split(hintStyle.Width(monitorWidth-2).Render(l), "\n")...)
		}
	}
	return style.Render(strings.Join(lines, "\n"))
}

// viewChat renders a responsive split layout: Chat conversation on the left, Execution monitor on the right.
func (m Model) viewChat() string {
	m.syncRoleAgents()
	// Total terminal width calculation (minimum 60 columns)
	totalWidth := viewWidth
	if totalWidth < 60 {
		totalWidth = 80
	}

	// Allocate 65% for chat, 35% for execution monitor
	chatWidth, monitorWidth := m.chatLayout()

	// The rows the two columns share. Everything else is the chrome.
	rows := m.contentRows()

	// Update text input width to match full terminal width as footer
	m.Chat.Input.Width = totalWidth - 4

	chatStyle := lipgloss.NewStyle().
		Width(chatWidth).
		PaddingRight(1).
		Border(lipgloss.NormalBorder(), false, true, false, false).
		BorderForeground(lipgloss.Color("8"))

	monitorStyle := lipgloss.NewStyle().
		Width(monitorWidth).
		PaddingLeft(1)

	// Left column: Chat
	chatBox, _ := m.renderChat(chatStyle, rows)

	// If the interactive wizard questionnaire is active, render it over the chat
	if m.Chat.Wizard.Active && m.Chat.Wizard.Stage < len(m.Chat.Wizard.Questions) {
		q := m.Chat.Wizard.Questions[m.Chat.Wizard.Stage]
		var wizLines []string
		wizLines = append(wizLines, title(fmt.Sprintf("⠸ Wizard de Arquitectura — Fase [%d/%d]", m.Chat.Wizard.Stage+1, len(m.Chat.Wizard.Questions))))
		wizLines = append(wizLines, subtitle(q.Title))
		wizLines = append(wizLines, body(q.Text))
		wizLines = append(wizLines, "")

		for i, opt := range q.Options {
			cursor := "   "
			if i == m.Chat.Wizard.Cursor {
				cursor = " > "
				wizLines = append(wizLines, cursor+bold(fmt.Sprintf("[%s] %s", opt.Letter, opt.Label)))
			} else {
				wizLines = append(wizLines, cursor+hint(fmt.Sprintf("[%s] %s", opt.Letter, opt.Label)))
			}
		}

		wizLines = append(wizLines, "")
		wizLines = append(wizLines, hint("↑↓ navegar • Enter seleccionar • Esc cancelar wizard"))

		// The options are the interaction: when the terminal is short the
		// question gives way, not the choices.
		box := chatStyle.Render(strings.Join(wizLines, "\n"))
		if lipgloss.Height(box) > rows {
			trimmed := append([]string{wizLines[0], wizLines[1]}, wizLines[3:]...)
			box = chatStyle.Render(strings.Join(trimmed, "\n"))
		}
		if lipgloss.Height(box) > rows {
			box = chatStyle.Render(strings.Join(wizLines[:min(len(wizLines), rows)], "\n"))
		}
		chatBox = box
	}

	// Right column: Monitor Kanban de Ejecución o Live Feed de Streaming
	var monitorBox string
	if m.Chat.SideTab == SidePanelLiveFeed {
		monitorBox = m.renderLiveFeed(monitorStyle, rows, monitorWidth)
	} else {
		monitorBox = m.renderMonitor(monitorStyle, rows, monitorWidth)
	}

	// Horizontal join of columns (occupying the full responsive width)
	columns := lipgloss.JoinHorizontal(lipgloss.Top, chatBox, monitorBox)

	// Header, main split area, and fixed bottom footer
	lines := []string{
		title("pandorx — Orquestador Gobernado"),
		"",
		columns,
		"",
		m.chatFooterBox(),
		m.chatKeysHint(),
	}

	return join(lines...)
}
