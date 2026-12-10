package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestListProjectsReadsConfigurationAndToleratesIncompleteDatabases(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PANDORX_HOME", home)
	projectsDir := filepath.Join(home, "projects")
	validDB := filepath.Join(projectsDir, "alpha-0123abcd", "pandorx.db")
	emptyDB := filepath.Join(projectsDir, "beta-1234abcd", "pandorx.db")
	corruptDB := filepath.Join(projectsDir, "gamma-2345abcd", "pandorx.db")

	db := openProjectTestDB(t, validDB)
	createdAt := time.Date(2026, 11, 24, 8, 30, 0, 0, time.UTC)
	if _, err := db.Exec(`INSERT INTO lineages (id, flow_name, task, state, status, created_at, payload) VALUES (?, ?, ?, ?, ?, ?, ?)`, "lineage-1", "flow", "task", "completed", "approved", createdAt, `{}`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	empty := openProjectTestDB(t, emptyDB)
	if err := empty.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(corruptDB), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(corruptDB, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(projectsDir, "residual-directory"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectsDir, "not-a-project"), []byte("ignore"), 0o600); err != nil {
		t.Fatal(err)
	}

	projects, err := ListProjects()
	if err != nil {
		t.Fatalf("ListProjects() error = %v", err)
	}
	if len(projects) != 4 {
		t.Fatalf("ListProjects() returned %d projects, want 4: %#v", len(projects), projects)
	}
	if projects[0].ID != "alpha-0123abcd" || projects[0].Name != "alpha" {
		t.Errorf("first project = (%q, %q), want alpha-0123abcd / alpha", projects[0].ID, projects[0].Name)
	}
	if projects[0].LineageCount != 1 || projects[0].LatestStatus != "approved" {
		t.Errorf("lineage summary = (%d, %q), want (1, approved)", projects[0].LineageCount, projects[0].LatestStatus)
	}
	if projects[0].LastActivity.IsZero() {
		t.Error("valid project has no activity timestamp")
	}
	if projects[0].WorkspacePath != "" {
		t.Errorf("unregistered workspace path = %q, want empty", projects[0].WorkspacePath)
	}
	if projects[1].ID != "beta-1234abcd" || projects[1].LineageCount != 0 {
		t.Errorf("empty project summary = %#v", projects[1])
	}
	if projects[2].ID != "gamma-2345abcd" || projects[2].DatabaseStatus == "Disponible" || projects[2].Warning == "" {
		t.Errorf("corrupt database was not reported gracefully: %#v", projects[2])
	}
	if projects[3].ID != "residual-directory" || projects[3].DatabaseStatus == "" {
		t.Errorf("directory without a database was not listed gracefully: %#v", projects[3])
	}
}

func TestListProjectsReturnsEmptyWhenProjectsDirectoryDoesNotExist(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	projects, err := ListProjects()
	if err != nil {
		t.Fatalf("ListProjects() error = %v", err)
	}
	if len(projects) != 0 {
		t.Errorf("ListProjects() returned %d entries, want none", len(projects))
	}
}

func TestProjectsHubRendersDetailsNavigatesAndReturnsToMenu(t *testing.T) {
	lastActivity := time.Date(2026, 11, 24, 8, 30, 0, 0, time.UTC)
	project := ProjectSummary{
		ID: "alpha-0123abcd", Name: "alpha", WorkspacePath: "/work/alpha",
		DatabasePath:   "/home/test/.pandorx/projects/alpha-0123abcd/pandorx.db",
		DatabaseStatus: "Disponible", LastActivity: lastActivity, LineageCount: 3,
		LatestState: "completed", LatestStatus: "approved",
		Decisions:  []ProjectDecisionSummary{{Title: "Arquitectura Hexagonal", Category: "arch"}},
		RecentJobs: []ProjectJobSummary{{Role: "implementer", Provider: "junie", Model: "gpt-test", State: "done", Task: "test task"}},
	}
	m := New(&pDetector{})
	m.Screen = ScreenProjectsHub
	m.Projects = ProjectsHub{Items: []ProjectSummary{project}, Picker: Picker{Options: []string{project.Name}}}

	view := m.View()
	for _, want := range []string{"Proyectos registrados (Hub)", "alpha"} {
		if !strings.Contains(view, want) {
			t.Errorf("hub view is missing %q:\n%s", want, view)
		}
	}

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if !m.Projects.Detail {
		t.Fatal("enter did not open the full project detail")
	}
	view = m.View()
	for _, want := range []string{"Proyecto: alpha", "Arquitectura Hexagonal", "implementer", "test task"} {
		if !strings.Contains(view, want) {
			t.Errorf("detail view is missing %q:\n%s", want, view)
		}
	}
	if !strings.Contains(view, project.DatabasePath) && !strings.Contains(view, "alpha-") && !strings.Contains(view, "0123abcd/pandorx.db") {
		t.Errorf("expanded project detail is missing database path:\n%s", view)
	}
	// Up and down in detail mode must NOT change the selected project
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = updated.(Model)
	if m.Projects.Picker.Cursor != 0 {
		t.Errorf("up in detail mode changed cursor to %d, want 0", m.Projects.Picker.Cursor)
	}

	// Esc returns to list, second Esc returns to menu
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Projects.Detail {
		t.Fatal("escape did not close detail mode")
	}
	if m.Screen != ScreenProjectsHub {
		t.Errorf("escape from detail returned to screen %q, want ScreenProjectsHub", m.Screen)
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Screen != ScreenMenu {
		t.Errorf("escape from list returned to screen %q, want the menu", m.Screen)
	}
}

func TestProjectsHubShowsEmptyStateAndSupportsPickerMovement(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenProjectsHub
	if view := m.View(); !strings.Contains(view, "No hay proyectos registrados") {
		t.Errorf("empty hub view does not explain the empty state:\n%s", view)
	}

	m.Projects = ProjectsHub{
		Items:  []ProjectSummary{{Name: "alpha"}, {Name: "beta"}},
		Picker: Picker{Options: []string{"alpha", "beta"}},
	}
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	if m.Projects.Picker.Cursor != 1 {
		t.Errorf("down moved cursor to %d, want 1", m.Projects.Picker.Cursor)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = updated.(Model)
	if m.Screen != ScreenMenu {
		t.Errorf("escape from empty/list view returned to screen %q, want the menu", m.Screen)
	}
}

func TestProjectsHubWrapsLongDetailsToTerminalWidth(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenProjectsHub
	m.Projects = ProjectsHub{
		Items: []ProjectSummary{{
			Name:           strings.Repeat("long-project-name-", 5),
			DatabasePath:   filepath.Join(string(filepath.Separator), strings.Repeat("long-directory-", 8), "pandorx.db"),
			DatabaseStatus: "Disponible",
			Decisions:      []ProjectDecisionSummary{{Title: strings.Repeat("long-decision-", 6)}},
		}},
		Picker: Picker{Options: []string{strings.Repeat("long-project-name-", 5)}},
	}
	for _, detail := range []bool{false, true} {
		m.Projects.Detail = detail
		for i, line := range strings.Split(m.View(), "\n") {
			if width := lipgloss.Width(line); width > 80 {
				t.Errorf("detail=%v line %d is %d columns wide, want at most 80: %q", detail, i, width, line)
			}
		}
	}
}

func TestProjectsHubMenuEntryStartsProjectLoad(t *testing.T) {
	t.Setenv("PANDORX_HOME", t.TempDir())
	m := New(&pDetector{})
	m.Menu.Picker.Cursor = menuProjects
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.Screen != ScreenProjectsHub || !m.Projects.Loading {
		t.Fatalf("menu entry state = (%v, %#v), want projects hub loading", m.Screen, m.Projects)
	}
	if cmd == nil {
		t.Fatal("opening the projects hub did not schedule an inventory load")
	}
	msg := cmd()
	if _, ok := msg.(projectsLoadedMsg); !ok {
		t.Errorf("inventory command returned %T, want projectsLoadedMsg", msg)
	}
}

func openProjectTestDB(t *testing.T, path string) *platsqlite.DB {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := platsqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func containsProjectValue(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
