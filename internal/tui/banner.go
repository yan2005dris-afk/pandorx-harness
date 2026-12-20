package tui

import (
	"strings"
)

// bannerMinWidth is the width of the terminal the menu needs to draw the
// banner: the widest line of the drawing is 47 columns.
const bannerMinWidth = 47

// bannerMinHeight is the minimum terminal height to draw the full ASCII banner;
// shorter terminals auto-collapse to a compact title header.
const bannerMinHeight = 30

// bannerLinesFixed are the six lines of the banner, hand-authored. The drawing
// says "pandorx" and nothing else: the menu does not need a second title
// above it.
var bannerLinesFixed = []string{
	"                          _",
	" _ __    __ _  _ __    __| |  ___   _ __ __  __",
	"| '_ \\  / _` || '_ \\  / _` | / _ \\ | '__|\\ \\/ /",
	"| |_) || (_| || | | || (_| || (_) || |    >  <",
	"| .__/  \\__,_||_| |_| \\__,_| \\___/ |_|   /_/\\_\\",
	"|_|",
}

// renderBanner draws the banner, one titleStyle line per row of the drawing.
func renderBanner() string {
	lines := make([]string, 0, len(bannerLinesFixed))
	for _, line := range bannerLinesFixed {
		lines = append(lines, titleStyle.Render(line))
	}
	return strings.Join(lines, "\n")
}

// bannerVisible reports whether the menu should draw the banner for this
// terminal width.
func bannerVisible(width int) bool {
	return width >= bannerMinWidth
}

// bannerVisibleForSize reports whether the menu should draw the full ASCII
// banner given both terminal width and height. Auto-collapses on short
// terminals (height > 0 && height < 30) or narrow terminals (width > 0 && width < 47).
func bannerVisibleForSize(width, height int) bool {
	if height > 0 && height < bannerMinHeight {
		return false
	}
	if width > 0 && width < bannerMinWidth {
		return false
	}
	return effectiveWidth(width) >= bannerMinWidth
}
