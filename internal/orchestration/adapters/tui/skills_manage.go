package tui

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// The entries of the "Manage skills" submenu.
const (
	skillsEntryDetect = iota
	skillsEntryAgents
	skillsEntryInstall
)

// Copy of the skills screens. The views render these strings; the tests
// assert them through the same constants so a copy change is one edit.
const (
	skillsManageTitle        = "pandorx - gestionar skills"
	skillsManageDetect       = "Detectar skills sueltas"
	skillsManageAgents       = "Skills por agente"
	skillsManageInstall      = "Instalar y verificar skills"
	skillsDetectTitle        = "pandorx - detectar skills sueltas"
	skillsDetectScanning     = "Buscando skills sueltas..."
	skillsDetectRunning      = "Centralizando las skills seleccionadas..."
	skillsDetectPrompt       = "Elegi cuales centralizar"
	skillsNoLooseSkills      = "No se encontraron skills sueltas"
	skillsNothingCentralized = "No se centralizo nada."
	skillsCentralized        = "centralizada"
	skillsNew                = "nuevo"
	skillsAlreadyCentral     = "ya centralizada"
	skillsSkipped            = "omitida"
	skillsAgentsTitle        = "pandorx - skills por agente"
	skillsAgentsPrompt       = "Elegi un agente"
	skillsAssignedCount      = "%s  %d skills asignadas"
	skillsAgentDetail        = "Skills de %s"
	skillsSavedStatus        = "guardadas %d skills para %s"
	skillsUnsavedMarker      = "(sin guardar)"
)

// SkillsManage is the state of the "Manage skills" submenu.
type SkillsManage struct {
	Picker Picker
}

// newSkillsManage builds the submenu.
func newSkillsManage() SkillsManage {
	return SkillsManage{Picker: Picker{Options: []string{
		skillsManageDetect,
		skillsManageAgents,
		skillsManageInstall,
	}}}
}

// Styles shared by the skills screens. Rows are padded to a constant width
// before they are styled, so a style never changes the width of a row.
var (
	cursorRowStyle = lipgloss.NewStyle().Reverse(true).Bold(true)
)

// padRight pads text with spaces to width, measured with lipgloss.Width.
func padRight(text string, width int) string {
	if gap := width - lipgloss.Width(text); gap > 0 {
		return text + strings.Repeat(" ", gap)
	}
	return text
}

// fitWidth truncates text to width, ending with an ellipsis when it cuts.
func fitWidth(text string, width int) string {
	if width <= 0 || lipgloss.Width(text) <= width {
		return text
	}
	runes := []rune(text)
	for len(runes) > 0 && lipgloss.Width(string(runes))+1 > width {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

// rowWidth is the widest a list row may be: the content width of the
// panel it goes inside. The panel renders with a border and horizontal
// padding, so rows padded any wider wrap onto a second line.
func rowWidth() int {
	// The panel is bordered with one cell each side and padded one cell
	// each side, and lipgloss counts the padding inside Width().
	if w := viewWidth - 6; w > 30 {
		return w
	}
	return 30
}

// renderRow renders one list row: a marker column of constant width, then the
// text padded to width. The cursor row is reversed and an assigned row is
// green; neither changes the width.
func renderRow(selected, assigned bool, text string, width int) string {
	marker := "  "
	if selected {
		marker = "> "
	}
	row := padRight(marker+text, width)
	switch {
	case selected:
		return cursorRowStyle.Render(row)
	case assigned:
		return successStyle.Render(row)
	}
	return row
}

// checkbox renders the fixed-width checkbox.
func checkbox(on bool) string {
	if on {
		return "[x]"
	}
	return "[ ]"
}

// visibleRows is how many list rows fit on the terminal.
func (m Model) visibleRows() int {
	if m.Height <= 0 {
		return 12
	}
	if rows := m.Height - 12; rows > 3 {
		return rows
	}
	return 3
}

// window keeps the cursor inside the visible rows and returns the new offset
// and the range of rows to draw.
func window(cursor, offset, total, size int) (newOffset, start, end int) {
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+size {
		offset = cursor - size + 1
	}
	if offset < 0 {
		offset = 0
	}
	end = offset + size
	if end > total {
		end = total
	}
	return offset, offset, end
}

// keyFooter renders the footer of a skills screen: the key caps with their
// hints, separated by three spaces, only for the keys the step listens to.
func keyFooter(parts ...string) string {
	var b strings.Builder
	for i := 0; i+1 < len(parts); i += 2 {
		if b.Len() > 0 {
			b.WriteString("   ")
		}
		b.WriteString(keyCapStyle.Render(parts[i]))
		b.WriteString(" ")
		b.WriteString(hintStyle.Render(parts[i+1]))
	}
	return b.String()
}

// updateSkillsManage handles the keys of the submenu.
func (m Model) updateSkillsManage(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "up", "k":
		m.SkillsManage.Picker.Move(-1)
	case "down", "j":
		m.SkillsManage.Picker.Move(1)
	case "esc":
		m.popScreen()
	case "enter":
		switch m.SkillsManage.Picker.Cursor {
		case skillsEntryDetect:
			return m.openSkillsDetect()
		case skillsEntryAgents:
			return m.openSkillsAgents()
		case skillsEntryInstall:
			m.Skills = Skills{manageOnly: true}
			m.pushScreen(ScreenSkills)
			return m, m.skillsCmd()
		}
	}
	return m, nil
}

// viewSkillsManage renders the submenu.
func (m Model) viewSkillsManage() string {
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}
	lines := []string{
		title(skillsManageTitle),
		"",
		panelStyle.Width(w).Render(m.SkillsManage.Picker.View()),
		"",
	}
	footer := keyFooter(
		"[↑/↓]", "elegir",
		"[Enter]", "continuar",
		"[Esc]", "volver",
	)
	lines = append(lines, footer)
	return join(lines...)
}

// skillsReloadCmd reads the catalog skills again.
func (m Model) skillsReloadCmd() tea.Cmd {
	caps := m.Capabilities
	if caps == nil {
		return nil
	}
	return func() tea.Msg {
		skills, err := caps.ListSkills(context.Background())
		return skillsCatalogMsg{skills: skills, err: err}
	}
}

// skillsCatalogMsg carries the reloaded catalog skills.
type skillsCatalogMsg struct {
	skills []governance.Skill
	err    error
}

// skillsCatalogReloaded replaces the skills of the by-agent screen.
func (m Model) skillsCatalogReloaded(msg skillsCatalogMsg) (tea.Model, tea.Cmd) {
	if msg.err == nil {
		m.SkillsAgents.setSkills(msg.skills)
	}
	return m, nil
}

// assignedSet is the set of skills an agent has in the manifest. An agent
// without an explicit list has the shared skills of the manifest.
func assignedSet(t agents.ManifestTargets, id agents.AgentID) map[string]bool {
	list := t.Skills
	if explicit, ok := t.AgentSkills[id]; ok {
		list = explicit
	}
	set := make(map[string]bool, len(list))
	for _, s := range list {
		set[s] = true
	}
	return set
}
