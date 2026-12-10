package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// wrapIndented wraps text onto multiple lines with a hanging indent matching the prefix.
func wrapIndented(prefix, content string, innerWidth int) []string {
	prefixWidth := lipgloss.Width(prefix)
	avail := innerWidth - prefixWidth
	if avail < 12 {
		avail = 12
	}
	indent := strings.Repeat(" ", prefixWidth)
	words := strings.Fields(content)
	if len(words) == 0 {
		return []string{prefix}
	}
	var lines []string
	currentLine := prefix + words[0]
	currentLen := prefixWidth + lipgloss.Width(words[0])

	for _, w := range words[1:] {
		wLen := lipgloss.Width(w)
		if currentLen+1+wLen <= innerWidth {
			currentLine += " " + w
			currentLen += 1 + wLen
		} else {
			lines = append(lines, currentLine)
			currentLine = indent + w
			currentLen = prefixWidth + wLen
		}
	}
	lines = append(lines, currentLine)
	return lines
}

// simplifySkippedReason shortens overly verbose file/path error strings to prevent TUI blowouts.
func simplifySkippedReason(reason string) string {
	r := strings.TrimSpace(reason)
	if strings.Contains(r, "the body of the skill") && strings.Contains(r, "no such file or directory") {
		return "no instalado en la máquina (ejecuta su instalación)"
	}
	if len(r) > 55 {
		return r[:52] + "..."
	}
	return r
}

// formatApplyingStepsTree groups flat apply step strings into a clean hierarchical tree.
func formatApplyingStepsTree(steps []string) []string {
	innerWidth := viewWidth - 8
	if innerWidth < 30 {
		innerWidth = 68
	}

	type skillEntry struct {
		agents []string
		mech   string
	}
	skillMap := make(map[string]skillEntry)
	var skillOrder []string

	mcpMap := make(map[string][]string)
	var mcpOrder []string

	roleMap := make(map[string][]string)
	var roleOrder []string

	var models []string
	var hooks []string
	var skipped []string
	var other []string

	for _, step := range steps {
		trimmed := strings.TrimSpace(step)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "✓ ") || strings.HasPrefix(trimmed, "! ") || strings.HasPrefix(trimmed, "● ") {
			other = append(other, trimmed)
			continue
		}
		if strings.HasPrefix(trimmed, "Modelos:") {
			models = append(models, trimmed)
			continue
		}
		if strings.HasPrefix(trimmed, "Skills ") {
			// "Skills claude: rtk (enlace)"
			rest := strings.TrimPrefix(trimmed, "Skills ")
			colonIdx := strings.Index(rest, ":")
			if colonIdx > 0 {
				agent := strings.TrimSpace(rest[:colonIdx])
				rest2 := strings.TrimSpace(rest[colonIdx+1:])
				parenOpen := strings.Index(rest2, "(")
				parenClose := strings.Index(rest2, ")")
				skillName := rest2
				mech := ""
				if parenOpen > 0 && parenClose > parenOpen {
					skillName = strings.TrimSpace(rest2[:parenOpen])
					mech = strings.TrimSpace(rest2[parenOpen+1 : parenClose])
				}
				if _, ok := skillMap[skillName]; !ok {
					skillOrder = append(skillOrder, skillName)
				}
				e := skillMap[skillName]
				e.agents = append(e.agents, agent)
				if mech != "" {
					e.mech = mech
				}
				skillMap[skillName] = e
				continue
			}
		}
		if strings.HasPrefix(trimmed, "MCP ") {
			// "MCP claude: codebase-memory (config)"
			rest := strings.TrimPrefix(trimmed, "MCP ")
			colonIdx := strings.Index(rest, ":")
			if colonIdx > 0 {
				agent := strings.TrimSpace(rest[:colonIdx])
				rest2 := strings.TrimSpace(rest[colonIdx+1:])
				parenOpen := strings.Index(rest2, "(")
				serverName := rest2
				if parenOpen > 0 {
					serverName = strings.TrimSpace(rest2[:parenOpen])
				}
				if _, ok := mcpMap[serverName]; !ok {
					mcpOrder = append(mcpOrder, serverName)
				}
				mcpMap[serverName] = append(mcpMap[serverName], agent)
				continue
			}
		}
		if strings.HasPrefix(trimmed, "Rol ") {
			// "Rol claude: implementer (harness)"
			rest := strings.TrimPrefix(trimmed, "Rol ")
			colonIdx := strings.Index(rest, ":")
			if colonIdx > 0 {
				agent := strings.TrimSpace(rest[:colonIdx])
				rest2 := strings.TrimSpace(rest[colonIdx+1:])
				parenOpen := strings.Index(rest2, "(")
				roleName := rest2
				if parenOpen > 0 {
					roleName = strings.TrimSpace(rest2[:parenOpen])
				}
				if _, ok := roleMap[roleName]; !ok {
					roleOrder = append(roleOrder, roleName)
				}
				roleMap[roleName] = append(roleMap[roleName], agent)
				continue
			}
		}
		if strings.HasPrefix(trimmed, "Hook:") {
			hooks = append(hooks, strings.TrimSpace(strings.TrimPrefix(trimmed, "Hook:")))
			continue
		}
		if strings.Contains(trimmed, "no se publico") {
			skipped = append(skipped, trimmed)
			continue
		}
		other = append(other, trimmed)
	}

	var res []string
	for _, m := range models {
		res = append(res, "✓ "+m)
	}

	if len(skillOrder) > 0 {
		res = append(res, "✓ Enlaces y runtime de pandorx (skills)")
		for _, name := range skillOrder {
			e := skillMap[name]
			content := strings.Join(e.agents, ", ")
			if e.mech != "" {
				content += fmt.Sprintf(" (%s)", e.mech)
			}
			prefix := fmt.Sprintf("    ↳ %s: ", name)
			wrapped := wrapIndented(prefix, content, innerWidth)
			res = append(res, wrapped...)
		}
	}

	if len(mcpOrder) > 0 {
		res = append(res, "✓ Servidores MCP enlazados")
		for _, name := range mcpOrder {
			agents := mcpMap[name]
			prefix := fmt.Sprintf("    ↳ %s: ", name)
			content := strings.Join(agents, ", ")
			wrapped := wrapIndented(prefix, content, innerWidth)
			res = append(res, wrapped...)
		}
	}

	if len(roleOrder) > 0 {
		res = append(res, "✓ Roles asignados a agentes")
		for _, name := range roleOrder {
			agents := roleMap[name]
			prefix := fmt.Sprintf("    ↳ %s: ", name)
			content := strings.Join(agents, ", ")
			wrapped := wrapIndented(prefix, content, innerWidth)
			res = append(res, wrapped...)
		}
	}

	if len(hooks) > 0 {
		res = append(res, "✓ Hooks de gobernanza")
		prefix := "    ↳ "
		content := strings.Join(hooks, ", ")
		wrapped := wrapIndented(prefix, content, innerWidth)
		res = append(res, wrapped...)
	}

	for _, s := range skipped {
		colonIdx := strings.Index(s, ": no se publico (")
		if colonIdx > 0 && strings.HasSuffix(s, ")") {
			who := s[:colonIdx]
			reason := s[colonIdx+len(": no se publico (") : len(s)-1]
			cleanReason := simplifySkippedReason(reason)
			prefix := "! " + who + ": no se publico ("
			wrapped := wrapIndented(prefix, cleanReason+")", innerWidth)
			res = append(res, wrapped...)
		} else {
			res = append(res, "! "+s)
		}
	}

	for _, o := range other {
		res = append(res, o)
	}

	return res
}

// applyingVisibleRows calculates how many step lines fit in the terminal window.
func (m Model) applyingVisibleRows() int {
	if m.Height <= 0 {
		return 12
	}
	// Reserve space for title (2), margin/footer (4), box borders/padding (4).
	if rows := m.Height - 10; rows > 4 {
		return rows
	}
	return 4
}

// viewApplying renders the applying screen.
func (m Model) viewApplying() string {
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}

	lines := []string{title("pandorx - configuracion aplicada"), ""}
	var stepLines []string

	// Render progress tree if there are batch items
	if len(m.Applying.ProgressItems) > 0 {
		doneCount := 0
		failedCount := 0
		skippedCount := 0
		installingCount := 0
		for _, item := range m.Applying.ProgressItems {
			switch item.Status {
			case BatchDone:
				doneCount++
			case BatchFailed:
				failedCount++
			case BatchSkipped:
				skippedCount++
			case BatchInstalling:
				installingCount++
			}
		}
		total := len(m.Applying.ProgressItems)
		completed := doneCount + failedCount + skippedCount
		progressHeader := fmt.Sprintf("Instalación por lotes: %d/%d completados (%d ✓, %d skip, %d !)",
			completed, total, doneCount, skippedCount, failedCount)
		if installingCount > 0 {
			progressHeader += fmt.Sprintf(", %d instalando...", installingCount)
		}
		stepLines = append(stepLines, bold(progressHeader))
		stepLines = append(stepLines, "")

		maxVisible := m.applyingVisibleRows() - 4 // Reserve space for header
		if maxVisible < 3 {
			maxVisible = 3
		}
		offset := m.Applying.Cursor - maxVisible/2
		if offset < 0 {
			offset = 0
		}
		if offset > total-maxVisible {
			offset = total - maxVisible
		}
		if offset < 0 {
			offset = 0
		}
		end := offset + maxVisible
		if end > total {
			end = total
		}

		for i := offset; i < end; i++ {
			item := m.Applying.ProgressItems[i]
			cursor := ""
			if i == m.Applying.Cursor {
				cursor = "> "
			}
			var indicator string
			var label string
			var styleFunc func(string) string
			switch item.Status {
			case BatchDone:
				indicator = "✓"
				label = "completado"
				styleFunc = func(s string) string { return successStyle.Render(s) }
			case BatchSkipped:
				indicator = "–"
				label = "skip · ya disponible"
				styleFunc = func(s string) string { return subtleStyle.Render(s) }
			case BatchInstalling:
				indicator = "●"
				label = "instalando..."
				styleFunc = func(s string) string {
					return lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Render(s)
				}
			case BatchFailed:
				indicator = "!"
				label = "falló"
				styleFunc = func(s string) string { return errorStyle.Render(s) }
			default:
				indicator = "○"
				label = "pendiente"
				styleFunc = func(s string) string { return subtleStyle.Render(s) }
			}
			line := cursor + indicator + " " + item.ID
			if item.Kind != "" {
				line += " (" + item.Kind + ")"
			}
			line += " " + styleFunc("["+label+"]")
			stepLines = append(stepLines, body(line))
			if item.Error != "" && i == m.Applying.Cursor {
				stepLines = append(stepLines, subtleStyle.Render("      Error: "+item.Error))
			}
		}
	} else if len(m.Applying.Steps) == 0 && m.Applying.Err == nil {
		stepLines = append(stepLines, body("Aplicando configuración en agentes..."))
	} else {
		formattedSteps := formatApplyingStepsTree(m.Applying.Steps)
		maxVisible := m.applyingVisibleRows()
		totalSteps := len(formattedSteps)
		offset := m.Applying.Offset

		if offset < 0 {
			offset = 0
		}
		if totalSteps > maxVisible && offset > totalSteps-maxVisible {
			offset = totalSteps - maxVisible
		}

		end := offset + maxVisible
		if end > totalSteps {
			end = totalSteps
		}

		visibleSteps := formattedSteps
		if totalSteps > maxVisible {
			visibleSteps = formattedSteps[offset:end]
		}

		for _, step := range visibleSteps {
			stepLines = append(stepLines, body(step))
		}

		if totalSteps > maxVisible {
			scrollIndicator := hintStyle.Render(fmt.Sprintf("--- [%d-%d de %d] (usa ↑/↓ para desplazarte) ---", offset+1, end, totalSteps))
			stepLines = append(stepLines, scrollIndicator)
		}
	}

	// Show log panel if viewing logs
	if m.Applying.ShowingLog && len(m.Applying.ProgressItems) > 0 && m.Applying.Cursor < len(m.Applying.ProgressItems) {
		item := m.Applying.ProgressItems[m.Applying.Cursor]
		separator := strings.Repeat("─", 40)
		logLines := []string{
			"",
			bold(separator),
			bold("Logs: " + item.ID),
			bold(separator),
		}
		if item.Output != "" {
			for _, line := range strings.Split(item.Output, "\n") {
				logLines = append(logLines, subtleStyle.Render("  "+line))
			}
		} else {
			logLines = append(logLines, subtleStyle.Render("  (sin salida)"))
		}
		if item.Error != "" {
			logLines = append(logLines, errorText("  Error: "+item.Error))
		}
		logPanel := subtlePanelStyle.Width(w).Render(join(logLines...))
		stepLines = append(stepLines, logPanel)
	}

	if len(stepLines) > 0 {
		applyingPanel := panelStyle.Width(w).Render(join(stepLines...))
		lines = append(lines, applyingPanel, "")
	}

	if m.Applying.Err != nil {
		lines = append(lines, errorText(m.Applying.Err.Error()), "")
	}

	var footer string
	if len(m.Applying.ProgressItems) > 0 {
		if m.isBatchInstalling() {
			footer = fmt.Sprintf("%s %s   %s %s   %s",
				keyCapStyle.Render("[↑/↓]"), hintStyle.Render("navegar"),
				keyCapStyle.Render("[d]"), hintStyle.Render("logs"),
				subtleStyle.Render("Instalando componentes en segundo plano..."),
			)
		} else {
			footer = fmt.Sprintf("%s %s   %s %s   %s %s   %s %s",
				keyCapStyle.Render("[↑/↓]"), hintStyle.Render("navegar"),
				keyCapStyle.Render("[d]"), hintStyle.Render("logs"),
				keyCapStyle.Render("[Enter]"), hintStyle.Render("siguiente"),
				keyCapStyle.Render("[Esc]"), hintStyle.Render("menu"),
			)
		}
	} else {
		footer = fmt.Sprintf("%s %s   %s %s   %s %s",
			keyCapStyle.Render("[↑/↓]"), hintStyle.Render("scroll"),
			keyCapStyle.Render("[Enter]"), hintStyle.Render("siguiente"),
			keyCapStyle.Render("[Esc]"), hintStyle.Render("menu"),
		)
	}
	lines = append(lines, footer)
	return join(lines...)
}

// viewComplete renders the last screen: what to run next.
func (m Model) viewComplete() string {
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}

	lines := []string{
		title("pandorx - listo"),
		"",
		body("La maquina esta configurada. Para delegar desde CLI:"),
		"",
	}

	steps := []string{
		body("1. pandorx delegation status      (la autorizacion en vigor)"),
		body("2. pandorx delegate --role implementer --task \"...\""),
		body("3. DBHub: configura npx -y @bytebase/dbhub@latest en tu cliente MCP"),
	}

	panel := subtlePanelStyle.Width(w).Render(join(steps...))
	lines = append(lines, panel, "")

	footer := fmt.Sprintf("%s %s",
		keyCapStyle.Render("[Esc]"), hintStyle.Render("volver al menu"),
	)
	lines = append(lines, footer)
	return join(lines...)
}
