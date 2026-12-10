package tui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// ansiPattern matches the escape sequences lipgloss emits around a styled
// string. The tests strip it to compare against the plain drawing.
var ansiPattern = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripANSI removes the styling escape sequences from a string.
func stripANSI(s string) string {
	return ansiPattern.ReplaceAllString(s, "")
}

// bannerLines are the six lines of the banner as the spec pins them.
var bannerLines = []string{
	"                          _",
	" _ __    __ _  _ __    __| |  ___   _ __ __  __",
	"| '_ \\  / _` || '_ \\  / _` | / _ \\ | '__|\\ \\/ /",
	"| |_) || (_| || | | || (_| || (_) || |    >  <",
	"| .__/  \\__,_||_| |_| \\__,_| \\___/ |_|   /_/\\_\\",
	"|_|",
}

// withViewWidth pins the terminal width for the duration of a test, so the
// menu view can be exercised at a known width.
func withViewWidth(t *testing.T, width int) {
	t.Helper()
	previous := viewWidth
	viewWidth = width
	t.Cleanup(func() { viewWidth = previous })
}

// TestRenderBannerExactLines pins S1: renderBanner draws exactly the six
// fixed lines of the banner, once the styling is stripped.
func TestRenderBannerExactLines(t *testing.T) {
	got := strings.Split(stripANSI(renderBanner()), "\n")
	if len(got) != len(bannerLines) {
		t.Fatalf("renderBanner draws %d lines, want %d:\n%s", len(got), len(bannerLines), stripANSI(renderBanner()))
	}
	for i, want := range bannerLines {
		if got[i] != want {
			t.Errorf("line %d is %q, want %q", i, got[i], want)
		}
	}
}

// TestBannerVisible pins S3: the banner is drawn only when the terminal is
// at least bannerMinWidth columns wide.
func TestBannerVisible(t *testing.T) {
	tests := []struct {
		name  string
		width int
		want  bool
	}{
		{"zero width", 0, false},
		{"one column short", 46, false},
		{"exactly the banner width", 47, true},
		{"a wide terminal", 80, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := bannerVisible(tt.width); got != tt.want {
				t.Errorf("bannerVisible(%d) = %v, want %v", tt.width, got, tt.want)
			}
		})
	}
}

// TestMenuAtNarrowWidthShowsTheTitleAndNoBanner pins S3: a terminal narrower
// than the banner keeps the title line and draws no banner.
func TestMenuAtNarrowWidthShowsTheTitleAndNoBanner(t *testing.T) {
	withViewWidth(t, 46)

	m := New(&pDetector{})
	m.Screen = ScreenMenu
	m.Height = 0

	out := m.viewMenu()
	if !strings.Contains(out, title("pandorx")) {
		t.Errorf("the menu at width 46 does not show the title:\n%s", stripANSI(out))
	}
	for i, line := range bannerLines {
		if strings.Contains(stripANSI(out), line) {
			t.Errorf("the menu at width 46 draws banner line %d:\n%s", i, stripANSI(out))
		}
	}
}

// TestMenuAtWideWidthShowsTheBannerAndNoTitle pins S1 and S2: a terminal at
// least bannerMinWidth columns wide draws the banner and no separate title.
func TestMenuAtWideWidthShowsTheBannerAndNoTitle(t *testing.T) {
	withViewWidth(t, 80)

	m := New(&pDetector{})
	m.Screen = ScreenMenu
	m.Height = 0

	out := m.viewMenu()
	plain := stripANSI(out)
	for i, line := range bannerLines {
		if !strings.Contains(plain, line) {
			t.Errorf("the menu at width 80 does not draw banner line %d:\n%s", i, plain)
		}
	}
	if strings.Contains(out, title("pandorx")) {
		t.Errorf("the menu at width 80 also draws the separate title line:\n%s", plain)
	}
}

// TestMenuLinesFitTheTerminalWidth pins S5: no line of the menu exceeds the
// terminal width when it is 80 columns.
func TestMenuLinesFitTheTerminalWidth(t *testing.T) {
	withViewWidth(t, 80)

	m := New(&pDetector{})
	m.Screen = ScreenMenu
	m.Height = 0

	for i, line := range strings.Split(m.viewMenu(), "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("line %d is %d columns wide, want at most 80:\n%q", i, w, line)
		}
	}
}
