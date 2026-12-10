package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// The styles of the setup. They are few on purpose: a terminal interface
// that competes with the content is a terminal interface nobody reads.
var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	subtitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("4"))
	boldStyle     = lipgloss.NewStyle().Bold(true)
	bodyStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("7"))
	hintStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	successStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))

	// Modern UI panel and badge styles
	panelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("62")).
			Padding(0, 1)

	badgeStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("6")).
			Bold(true)

	subtleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("241"))

	subtlePanelStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(lipgloss.Color("240")).
				Padding(0, 1)

	keyCapStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("6")).
			Bold(true)

	selectedRowStyle = lipgloss.NewStyle().
				Bold(true).
				Foreground(lipgloss.Color("15")).
				Background(lipgloss.Color("62"))

	warningStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("3"))

	badgeSuccessStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("2")).
				Bold(true)

	badgeWarningStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("3")).
				Bold(true)

	badgeErrorStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("1")).
			Bold(true)

	badgeMutedStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("241")).
			Bold(true)

	dividerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("240"))

	breadcrumbStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("241"))
)

// effectiveWidth returns the usable terminal width, falling back to viewWidth
// when the model has not yet received a WindowSizeMsg.
func effectiveWidth(width int) int {
	if width > 0 {
		return width
	}
	if viewWidth > 0 {
		return viewWidth
	}
	return 80
}

// panelWidth returns the Width() argument for a bordered panel so its rendered
// outer width (including 2 border columns) fits within the terminal width.
func panelWidth(width int) int {
	eff := effectiveWidth(width)
	w := eff - 4
	if w < 36 {
		w = eff - 2
	}
	if w < 16 {
		w = 16
	}
	return w
}

// innerWidth returns the usable text width inside a bordered panel with
// horizontal padding (1 col on each side).
func innerWidth(width int) int {
	iw := panelWidth(width) - 2
	if iw < 14 {
		iw = 14
	}
	return iw
}

// badge renders a semantic accent badge.
func badge(text string) string { return badgeStyle.Render(text) }

// badgeSuccess renders a positive status badge.
func badgeSuccess(text string) string { return badgeSuccessStyle.Render(text) }

// badgeWarning renders a warning status badge.
func badgeWarning(text string) string { return badgeWarningStyle.Render(text) }

// badgeError renders an error status badge.
func badgeError(text string) string { return badgeErrorStyle.Render(text) }

// badgeMuted renders a neutral/inactive status badge.
func badgeMuted(text string) string { return badgeMutedStyle.Render(text) }

// renderDivider renders a subtle horizontal rule of the given width.
func renderDivider(width int) string {
	if width < 4 {
		width = 4
	}
	return dividerStyle.Render(strings.Repeat("─", width))
}

// renderCallout renders a consistent styled callout for loading, empty, or error states.
func renderCallout(kind, text string, width int) string {
	iw := innerWidth(width)
	var content string
	switch kind {
	case "error":
		content = errorStyle.Width(iw).Render("✗ " + text)
	case "loading":
		content = hintStyle.Width(iw).Render("… " + text)
	default:
		content = bodyStyle.Width(iw).Render(text)
	}
	return subtlePanelStyle.Width(panelWidth(width)).Render(content)
}

// success renders a success or active indicator.
func success(text string) string { return successStyle.Render(text) }

// title renders the title of a step.
func title(text string) string { return titleStyle.Render(text) }

// subtitle renders a section header.
func subtitle(text string) string { return subtitleStyle.Render(text) }

// bold renders bold text.
func bold(text string) string { return boldStyle.Render(text) }

// viewWidth is the width of the terminal the interface draws on.
//
// The interface is one screen at a time in one terminal, so the width is a
// property of the process and not of the model. A paragraph that is not
// wrapped is a paragraph that another terminal shows cut in half.
var viewWidth = 80

// body renders a line of the step, wrapped to the width of the terminal.
func body(text string) string {
	if viewWidth > 4 {
		return bodyStyle.Width(viewWidth - 2).Render(text)
	}
	return bodyStyle.Render(text)
}

// hint renders the keys the step listens to, wrapped to the terminal.
func hint(text string) string {
	if viewWidth > 4 {
		return hintStyle.Width(viewWidth - 2).Render(text)
	}
	return hintStyle.Render(text)
}

// errorText renders a failure.
func errorText(text string) string { return errorStyle.Render(text) }

// join renders the lines of a screen.
func join(lines ...string) string {
	return strings.Join(lines, "\n")
}
