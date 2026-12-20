package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// keyBind pairs a key label with its short action description for renderFooter.
type keyBind struct {
	Key   string
	Label string
}

// renderFooter renders key-binding hints as styled keycaps, wrapping cleanly
// between items so no line exceeds the available terminal width.
func renderFooter(keys []keyBind, width int) string {
	if len(keys) == 0 {
		return ""
	}
	maxW := effectiveWidth(width) - 2
	if maxW < 20 {
		maxW = 20
	}

	const sep = "   "
	sepW := lipgloss.Width(sep)

	var lines []string
	var current string
	currentW := 0

	for _, k := range keys {
		item := keyCapStyle.Render("["+k.Key+"]") + " " + hintStyle.Render(k.Label)
		itemW := lipgloss.Width(item)

		if current == "" {
			current = item
			currentW = itemW
			continue
		}
		if currentW+sepW+itemW <= maxW {
			current += sep + item
			currentW += sepW + itemW
		} else {
			lines = append(lines, current)
			current = item
			currentW = itemW
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return strings.Join(lines, "\n")
}

// breadcrumbs builds the navigation trail from m.ScreenStack, the current
// screen, and any optional sub-level labels.
func (m Model) breadcrumbs(extra ...string) []string {
	trail := make([]string, 0, len(m.ScreenStack)+1+len(extra))
	for _, s := range m.ScreenStack {
		trail = append(trail, s.String())
	}
	trail = append(trail, m.Screen.String())
	for _, e := range extra {
		if strings.TrimSpace(e) != "" {
			trail = append(trail, e)
		}
	}
	return trail
}

// renderShell composes a standard screen layout: optional breadcrumb trail,
// title, body content, and footer.
func renderShell(titleText string, breadcrumbs []string, bodyContent string, footer string, width int) string {
	maxW := effectiveWidth(width) - 2
	if maxW < 20 {
		maxW = 20
	}

	lines := make([]string, 0, 6)
	if len(breadcrumbs) > 1 {
		crumbLine := strings.Join(breadcrumbs, " › ")
		lines = append(lines, breadcrumbStyle.Width(maxW).Render(crumbLine))
	}
	if titleText != "" {
		lines = append(lines, titleStyle.Width(maxW).Render(titleText))
	}
	if bodyContent != "" {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, bodyContent)
	}
	if footer != "" {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, footer)
	}
	return strings.Join(lines, "\n")
}

// listMaxVisible calculates how many list rows fit comfortably in the terminal
// height, reserving lines for header, chrome, and footer.
func listMaxVisible(height int, reservedLines int) int {
	if height <= 0 {
		return 7
	}
	avail := height - reservedLines
	if avail < 3 {
		return 3
	}
	if avail > 15 {
		return 15
	}
	return avail
}

// detailMaxHeight calculates how many content lines fit in a detail viewport.
// Returns 0 when height is unknown (no vertical clipping).
func detailMaxHeight(height int, reservedLines int) int {
	if height <= 0 {
		return 0
	}
	avail := height - reservedLines
	if avail < 5 {
		return 5
	}
	return avail
}

// renderScrollableList renders a windowed picker list with unified active-row
// highlighting and ↑/↓ N más scroll indicators.
func renderScrollableList(p Picker, maxVisible int, width int) string {
	if len(p.Options) == 0 {
		return ""
	}
	if maxVisible <= 0 {
		maxVisible = 7
	}

	start := 0
	if p.Cursor >= maxVisible {
		start = p.Cursor - maxVisible + 1
	}
	end := start + maxVisible
	if end > len(p.Options) {
		end = len(p.Options)
		if end-maxVisible >= 0 {
			start = end - maxVisible
		} else {
			start = 0
		}
	}

	iw := innerWidth(width)
	lines := make([]string, 0, (end-start)+2)

	if start > 0 {
		lines = append(lines, subtleStyle.Render(fmt.Sprintf("  ↑ %d más", start)))
	}
	for i := start; i < end; i++ {
		if i == p.Cursor {
			lines = append(lines, selectedRowStyle.Width(iw).Render("> "+p.Options[i]))
		} else {
			lines = append(lines, bodyStyle.Width(iw).Render("  "+p.Options[i]))
		}
	}
	if end < len(p.Options) {
		lines = append(lines, subtleStyle.Render(fmt.Sprintf("  ↓ %d más", len(p.Options)-end)))
	}
	return strings.Join(lines, "\n")
}

// renderScrollableDetail slices multi-line detail content to fit maxHeight
// lines starting at offset, adding ↑/↓ N más indicators when clipped.
func renderScrollableDetail(content string, offset int, maxHeight int) (string, int) {
	allLines := strings.Split(content, "\n")
	if maxHeight <= 0 || len(allLines) <= maxHeight {
		return content, 0
	}

	maxOffset := len(allLines) - maxHeight
	if offset < 0 {
		offset = 0
	}
	if offset > maxOffset {
		offset = maxOffset
	}

	viewHeight := maxHeight
	hasAbove := offset > 0
	hasBelow := offset+viewHeight < len(allLines)
	if hasAbove && viewHeight > 2 {
		viewHeight--
	}
	if hasBelow && viewHeight > 2 {
		viewHeight--
	}
	end := offset + viewHeight
	if end > len(allLines) {
		end = len(allLines)
	}

	out := make([]string, 0, viewHeight+2)
	if hasAbove {
		out = append(out, subtleStyle.Render(fmt.Sprintf("  ↑ %d más", offset)))
	}
	out = append(out, allLines[offset:end]...)
	if end < len(allLines) {
		out = append(out, subtleStyle.Render(fmt.Sprintf("  ↓ %d más", len(allLines)-end)))
	}
	return strings.Join(out, "\n"), maxOffset
}
