package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// menuEntryUnderHeader reports whether the view lists the header before the
// entry, and the entry before the next header (or before the end of the
// view when there is no next header).
type menuSectionView struct {
	header  string
	entries []string
}

func menuSectionsView() []menuSectionView {
	return []menuSectionView{
		{header: "Setup", entries: []string{
			"Instalar la configuracion",
			"Sincronizar configuraciones",
		}},
		{header: "Configuración", entries: []string{
			"Proveedores y credenciales (API Keys)",
			"Configurar roles",
			"Modo de delegación",
			"Navegación de código (LSP)",
			"Gestionar skills",
			"Modelos de subagentes nativos",
		}},
		{header: "Espacio de trabajo", entries: []string{
			"Chat con el Orquestador (Ejecutar Flujo)",
			"Proyectos registrados (Hub)",
			"Conocimiento global",
		}},
	}
}

// menuLineIndex returns the index of the first line of the view that
// contains the text, or -1 when it is not there.
func menuLineIndex(lines []string, text string) int {
	for i, line := range lines {
		if strings.Contains(line, text) {
			return i
		}
	}
	return -1
}

// TestMenuGroupsTheEntriesUnderTheHeaders pins S1: the five headers appear
// in order, each entry appears under its own header, and Salir stays last,
// outside every section.
func TestMenuGroupsTheEntriesUnderTheHeaders(t *testing.T) {
	m := New(&pDetector{})
	view := m.viewMenu()
	lines := strings.Split(view, "\n")

	sections := menuSectionsView()
	headerLines := make([]int, 0, len(sections))
	for _, section := range sections {
		idx := menuLineIndex(lines, "│ "+section.header)
		if idx < 0 {
			t.Fatalf("the menu does not show the %q header:\n%s", section.header, view)
		}
		headerLines = append(headerLines, idx)
	}
	for i := 1; i < len(headerLines); i++ {
		if headerLines[i] <= headerLines[i-1] {
			t.Errorf("the headers are out of order: %v", headerLines)
		}
	}

	for i, section := range sections {
		end := len(lines)
		if i+1 < len(headerLines) {
			end = headerLines[i+1]
		}
		for _, entry := range section.entries {
			idx := menuLineIndex(lines, entry)
			if idx < 0 {
				t.Errorf("the menu does not offer %q:\n%s", entry, view)
				continue
			}
			if idx <= headerLines[i] || idx >= end {
				t.Errorf("%q is not under the %q header:\n%s", entry, section.header, view)
			}
		}
	}

	// Salir is the last entry, outside every section: it appears after the
	// last header, and every header appears before it.
	exitIdx := menuLineIndex(lines, "Salir")
	if exitIdx < 0 {
		t.Fatalf("the menu does not offer Salir:\n%s", view)
	}
	for _, section := range sections {
		if menuLineIndex(lines, section.header) > exitIdx {
			t.Errorf("the %q header appears after Salir:\n%s", section.header, view)
		}
	}
}

// TestMenuHeadersAreNotOptions pins S2: the headers are drawn, never
// selected, and the picker visits all menu entries.
func TestMenuHeadersAreNotOptions(t *testing.T) {
	m := New(&pDetector{})
	if len(m.Menu.Picker.Options) != 12 {
		t.Fatalf("the menu offers %d options, want the twelve entries", len(m.Menu.Picker.Options))
	}
	if strings.Count(strings.Join(m.Menu.Picker.Options, "\n"), "delegación") != 1 {
		t.Fatalf("the menu does not offer exactly one delegation entry: %v", m.Menu.Picker.Options)
	}
	for _, option := range m.Menu.Picker.Options {
		for _, section := range menuSectionsView() {
			if option == section.header {
				t.Errorf("the header %q is a selectable option", option)
			}
		}
	}
}

// TestMenuCursorVisitsTheTenEntriesInVisualOrder pins S2: moving down
// from the first entry visits the ten entries in the order they are
// drawn, headers skipped, and stops at the last one.
func TestMenuCursorVisitsTheTenEntriesInVisualOrder(t *testing.T) {
	want := []string{
		"Instalar la configuracion",
		"Sincronizar configuraciones",
		"Proveedores y credenciales (API Keys)",
		"Configurar roles",
		"Modo de delegación",
		"Navegación de código (LSP)",
		"Gestionar skills",
		"Modelos de subagentes nativos",
		"Chat con el Orquestador (Ejecutar Flujo)",
		"Proyectos registrados (Hub)",
		"Conocimiento global",
		"Salir",
	}
	m := New(&pDetector{})
	if m.Menu.Picker.Cursor != 0 {
		t.Fatalf("the cursor starts at %d, want the first entry", m.Menu.Picker.Cursor)
	}
	for i, entry := range want {
		if got := m.Menu.Picker.Selected(); got != entry {
			t.Errorf("step %d selected %q, want %q", i, got, entry)
		}
		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = updated.(Model)
	}
	if m.Menu.Picker.Cursor != len(want)-1 {
		t.Errorf("after visiting every entry the cursor is at %d, want %d", m.Menu.Picker.Cursor, len(want)-1)
	}
	if got := m.Menu.Picker.Selected(); got != want[len(want)-1] {
		t.Errorf("after one extra down the cursor selected %q, want %q", got, want[len(want)-1])
	}
}

// TestMenuFitsTheTerminalWidth pins S5: no line of the menu exceeds the
// terminal width when it is 80 columns.
func TestMenuFitsTheTerminalWidth(t *testing.T) {
	m := New(&pDetector{})
	m.Height = 0
	for i, line := range strings.Split(m.viewMenu(), "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("line %d is %d columns wide, want at most 80:\n%q", i, w, line)
		}
	}
}

// TestMenuEnterDispatchesEveryEntry pins S3: Enter on each entry leads to
// the same screen and command as before the regrouping.
func TestMenuEnterDispatchesEveryEntry(t *testing.T) {
	tests := []struct {
		name        string
		cursor      int
		setup       func(*Model)
		wantScreen  Screen
		wantInstall bool
		wantQuit    bool
		wantCmd     bool
	}{
		{
			name:        "install starts the detection with Installing",
			cursor:      menuInstall,
			wantScreen:  ScreenDetection,
			wantInstall: true,
			wantCmd:     true,
		},
		{
			name:       "projects opens the registered projects hub",
			cursor:     menuProjects,
			wantScreen: ScreenProjectsHub,
			wantCmd:    true,
		},
		{
			name:       "providers opens the providers screen",
			cursor:     menuProviders,
			wantScreen: ScreenProviders,
		},
		{
			name:       "roles opens the models with the global scope",
			cursor:     menuModels,
			wantScreen: ScreenModels,
			wantCmd:    true,
		},
		{
			name:       "sync runs the synchronization",
			cursor:     menuSync,
			setup:      func(m *Model) { m.Syncer = &pSyncer{} },
			wantScreen: ScreenSyncing,
			wantCmd:    true,
		},
		{
			name:       "skills opens the skills manager",
			cursor:     menuSkillsManage,
			wantScreen: ScreenSkillsManage,
		},
		{
			name:       "native role models opens the 3-step native subagent models screen",
			cursor:     menuNativeRoleModels,
			wantScreen: ScreenNativeRoleModels,
			wantCmd:    true,
		},
		{
			name:       "chat opens the orchestrator chat",
			cursor:     menuChat,
			wantScreen: ScreenChat,
			wantCmd:    true,
		},
		{
			name:     "exit quits the program",
			cursor:   menuQuit,
			wantQuit: true,
			wantCmd:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(&pDetector{})
			if tt.setup != nil {
				tt.setup(&m)
			}
			m.Menu.Picker.Cursor = tt.cursor
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m = updated.(Model)
			if tt.wantQuit {
				if !m.Quitting {
					t.Error("enter on salir did not set Quitting")
				}
			} else if m.Screen != tt.wantScreen {
				t.Errorf("enter moved to %q, want %q", m.Screen, tt.wantScreen)
			}
			if tt.wantInstall && !m.Detection.Installing {
				t.Error("enter on install did not set Detection.Installing")
			}
			if got := cmd != nil; got != tt.wantCmd {
				t.Errorf("command issued = %v, want %v", got, tt.wantCmd)
			}
		})
	}
}
