package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestRenderFooterWrapsCleanly(t *testing.T) {
	keys := []keyBind{
		{Key: "↑/↓", Label: "elegir modelo"},
		{Key: "/", Label: "filtrar"},
		{Key: "Enter", Label: "seleccionar"},
		{Key: "x", Label: "quitar credencial"},
		{Key: "Esc", Label: "volver a los agentes"},
	}

	out := renderFooter(keys, 50)
	lines := strings.Split(out, "\n")
	if len(lines) < 2 {
		t.Fatalf("expected footer to wrap across multiple lines at width 50, got:\n%s", out)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > 48 {
			t.Errorf("footer line %d is %d columns wide, want <= 48: %q", i, w, line)
		}
	}
}

func TestRenderShellShowsBreadcrumbsWhenStacked(t *testing.T) {
	m := New(&pDetector{})
	m.pushScreen(ScreenProjectsHub)

	out := renderShell("Proyectos registrados (Hub)", m.breadcrumbs("alpha"), "body content", "[Esc] volver", 80)
	if !strings.Contains(out, "pandorx › Proyectos registrados (Hub) › alpha") {
		t.Errorf("expected breadcrumb trail in shell output, got:\n%s", out)
	}
	if !strings.Contains(out, "body content") {
		t.Errorf("expected body content in shell output, got:\n%s", out)
	}
}

func TestBannerAutoCollapsesOnShortOrNarrowTerminals(t *testing.T) {
	tests := []struct {
		name      string
		width     int
		height    int
		wantFull  bool
	}{
		{"tall and wide", 80, 35, true},
		{"short terminal collapses banner", 80, 24, false},
		{"narrow terminal collapses banner", 40, 35, false},
		{"unknown height and wide", 80, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(&pDetector{})
			m.Width = tt.width
			m.Height = tt.height
			view := m.viewMenu()
			hasArt := strings.Contains(view, "| '_ \\")
			if hasArt != tt.wantFull {
				t.Errorf("width=%d height=%d: hasASCIIArt=%v, want %v", tt.width, tt.height, hasArt, tt.wantFull)
			}
			if !strings.Contains(view, "Setup") || !strings.Contains(view, "Configuración") || !strings.Contains(view, "Espacio de trabajo") {
				t.Errorf("menu missing consolidated 3-group headers:\n%s", view)
			}
		})
	}
}

func TestScrollableListShowsOverflowIndicators(t *testing.T) {
	opts := make([]string, 12)
	for i := range opts {
		opts[i] = fmt.Sprintf("item-%02d", i+1)
	}

	p := Picker{Options: opts, Cursor: 5}
	out := renderScrollableList(p, 4, 80)
	if !strings.Contains(out, "↑ 2 más") {
		t.Errorf("expected top overflow indicator '↑ 2 más', got:\n%s", out)
	}
	if !strings.Contains(out, "↓ 6 más") {
		t.Errorf("expected bottom overflow indicator '↓ 6 más', got:\n%s", out)
	}
}

func TestDetailViewportScrollsWithJKAndUpDown(t *testing.T) {
	longLines := make([]string, 30)
	for i := range longLines {
		longLines[i] = fmt.Sprintf("Decision line %02d", i+1)
	}

	m := New(&pDetector{})
	m.Width = 80
	m.Height = 16
	m.Screen = ScreenKnowledgeHub
	m.Knowledge = KnowledgeHub{
		Items: []KnowledgeEntry{{
			ID:      "doc:long",
			Title:   "Long Doc",
			Content: strings.Join(longLines, "\n"),
		}},
		Picker: Picker{Options: []string{"Long Doc"}},
		Detail: true,
	}

	view0 := m.View()
	if !strings.Contains(view0, "↓ ") || !strings.Contains(view0, "más") {
		t.Fatalf("expected bottom scroll indicator on short terminal, got:\n%s", view0)
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	m = updated.(Model)
	if m.Knowledge.DetailOffset != 1 {
		t.Fatalf("expected DetailOffset=1 after 'j', got %d", m.Knowledge.DetailOffset)
	}
	if m.Knowledge.Picker.Cursor != 0 {
		t.Fatalf("expected Picker.Cursor unchanged in detail mode, got %d", m.Knowledge.Picker.Cursor)
	}

	view1 := m.View()
	if !strings.Contains(view1, "↑ 1 más") {
		t.Errorf("expected top scroll indicator '↑ 1 más' after scrolling down, got:\n%s", view1)
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = updated.(Model)
	if m.Knowledge.DetailOffset != 0 {
		t.Fatalf("expected DetailOffset=0 after Up, got %d", m.Knowledge.DetailOffset)
	}
}
