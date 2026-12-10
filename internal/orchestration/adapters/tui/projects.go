package tui

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// ProjectDecisionSummary is a recorded architectural decision.
type ProjectDecisionSummary struct {
	Title    string
	Category string
	Stage    string
}

// ProjectJobSummary is a recent background job or delegated execution.
type ProjectJobSummary struct {
	Role     string
	Provider string
	Model    string
	State    string
	Task     string
}

// ProjectSummary is the read-only information shown for one registered project.
type ProjectSummary struct {
	ID             string
	Name           string
	WorkspacePath  string
	DatabasePath   string
	DatabaseStatus string
	Warning        string
	LastActivity   time.Time
	LineageCount   int
	JobCount       int
	LatestState    string
	LatestStatus   string
	Decisions      []ProjectDecisionSummary
	RecentJobs     []ProjectJobSummary
}

// ProjectsHub is the state of the registered projects screen.
type ProjectsHub struct {
	Picker       Picker
	Items        []ProjectSummary
	Loading      bool
	Detail       bool
	DetailOffset int
	Err          error
}

type projectsLoadedMsg struct {
	items []ProjectSummary
	err   error
}

// ListProjects reads the locally registered project directories without
// creating or migrating any files.
func ListProjects() ([]ProjectSummary, error) {
	return listProjectsAt(filepath.Join(storage.DefaultStorageRoot(), "projects"))
}

func listProjectsAt(projectsDir string) ([]ProjectSummary, error) {
	entries, err := os.ReadDir(projectsDir)
	if os.IsNotExist(err) {
		return []ProjectSummary{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read registered projects: %w", err)
	}

	projects := make([]ProjectSummary, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		if isEphemeralWorktree(id) {
			continue
		}
		project := ProjectSummary{
			ID:             id,
			Name:           projectDisplayName(id),
			DatabasePath:   filepath.Join(projectsDir, id, "pandorx.db"),
			DatabaseStatus: "Sin base de datos",
		}
		inspectProjectDatabase(&project)
		projects = append(projects, project)
	}
	return projects, nil
}

// isEphemeralWorktree identifies transient worker directories created for delegated background jobs.
func isEphemeralWorktree(id string) bool {
	lower := strings.ToLower(id)
	if strings.Contains(lower, "job-") || strings.Contains(lower, "-job-") ||
		strings.Contains(lower, "worktree") || strings.Contains(lower, "-implementation-") {
		return true
	}
	return false
}

func projectDisplayName(id string) string {
	separator := strings.LastIndexByte(id, '-')
	if separator > 0 && len(id)-separator-1 == 8 {
		for _, digit := range id[separator+1:] {
			if !strings.ContainsRune("0123456789abcdefABCDEF", digit) {
				return id
			}
		}
		return id[:separator]
	}
	return id
}

func inspectProjectDatabase(project *ProjectSummary) {
	info, err := os.Stat(project.DatabasePath)
	if err != nil {
		if !os.IsNotExist(err) {
			project.DatabaseStatus = "No disponible"
			addProjectWarning(project, fmt.Sprintf("no se pudo inspeccionar la base de datos: %v", err))
		}
		return
	}
	project.LastActivity = info.ModTime()
	if walInfo, err := os.Stat(project.DatabasePath + "-wal"); err == nil && walInfo.ModTime().After(project.LastActivity) {
		project.LastActivity = walInfo.ModTime()
	}

	db, err := platsqlite.OpenReadOnly(project.DatabasePath)
	if err != nil {
		project.DatabaseStatus = "No disponible"
		addProjectWarning(project, fmt.Sprintf("no se pudo abrir la base de datos: %v", err))
		return
	}
	defer db.Close()
	project.DatabaseStatus = "Disponible"

	if projectTableExists(db, "lineages") {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM lineages`).Scan(&count); err != nil {
			addProjectWarning(project, fmt.Sprintf("no se pudieron contar los linajes: %v", err))
		} else {
			project.LineageCount = count
			var state, status, createdAt string
			err := db.QueryRow(`SELECT state, status, CAST(created_at AS TEXT) FROM lineages ORDER BY created_at DESC LIMIT 1`).Scan(&state, &status, &createdAt)
			if err == nil {
				project.LatestState = state
				project.LatestStatus = status
				if activity, ok := parseProjectTime(createdAt); ok && activity.After(project.LastActivity) {
					project.LastActivity = activity
				}
			} else if err != sql.ErrNoRows {
				addProjectWarning(project, fmt.Sprintf("no se pudo leer el estado reciente: %v", err))
			}
		}
	} else {
		project.DatabaseStatus = "Incompleta"
		addProjectWarning(project, "la tabla de linajes no existe")
	}

	if projectTableExists(db, "delegation_jobs") {
		if err := db.QueryRow(`SELECT COUNT(*) FROM delegation_jobs`).Scan(&project.JobCount); err != nil {
			addProjectWarning(project, fmt.Sprintf("no se pudieron contar los jobs: %v", err))
		} else {
			readRecentJobs(db, project)
		}
	}

	if projectTableExists(db, "project_decisions") {
		readProjectDecisions(db, project)
	}
}

func readRecentJobs(db *platsqlite.DB, project *ProjectSummary) {
	rows, err := db.Query(`SELECT role, provider, model, state, task FROM delegation_jobs ORDER BY created_at DESC LIMIT 5`)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var j ProjectJobSummary
		var task string
		if err := rows.Scan(&j.Role, &j.Provider, &j.Model, &j.State, &task); err != nil {
			continue
		}
		// Truncar task si es muy larga para lectura limpia
		task = strings.TrimSpace(strings.ReplaceAll(task, "\n", " "))
		if len(task) > 80 {
			task = task[:77] + "..."
		}
		j.Task = task
		project.RecentJobs = append(project.RecentJobs, j)
	}
}

func readProjectDecisions(db *platsqlite.DB, project *ProjectSummary) {
	rows, err := db.Query(`SELECT title, category, COALESCE(stage, '') FROM project_decisions ORDER BY updated_at DESC LIMIT 5`)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var d ProjectDecisionSummary
		if err := rows.Scan(&d.Title, &d.Category, &d.Stage); err != nil {
			continue
		}
		project.Decisions = append(project.Decisions, d)
	}
}

func projectTableExists(db *platsqlite.DB, name string) bool {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&count)
	return err == nil && count > 0
}

func parseProjectTime(value string) (time.Time, bool) {
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
		"2006-01-02",
	} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func addProjectWarning(project *ProjectSummary, warning string) {
	if project.Warning == "" {
		project.Warning = warning
		return
	}
	project.Warning += "; " + warning
}

func (m Model) projectsCmd() tea.Cmd {
	return func() tea.Msg {
		items, err := ListProjects()
		return projectsLoadedMsg{items: items, err: err}
	}
}

func (m Model) updateProjects(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case projectsLoadedMsg:
		m.Projects.Items = msg.items
		m.Projects.Err = msg.err
		m.Projects.Loading = false
		m.Projects.Picker = Picker{Options: projectPickerOptions(msg.items)}
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			if m.Projects.Detail {
				m.Projects.Detail = false
				m.Projects.DetailOffset = 0
				return m, nil
			}
			m.popScreen()
		case "enter":
			if !m.Projects.Loading && m.Projects.Err == nil && len(m.Projects.Items) > 0 {
				m.Projects.Detail = !m.Projects.Detail
				m.Projects.DetailOffset = 0
			}
		case "up", "k":
			if m.Projects.Detail {
				if m.Projects.DetailOffset > 0 {
					m.Projects.DetailOffset--
				}
			} else {
				m.Projects.Picker.Move(-1)
			}
		case "down", "j":
			if m.Projects.Detail {
				m.Projects.DetailOffset++
			} else {
				m.Projects.Picker.Move(1)
			}
		}
	}
	return m, nil
}

func projectPickerOptions(projects []ProjectSummary) []string {
	options := make([]string, 0, len(projects))
	for _, project := range projects {
		activity := formatProjectActivity(project.LastActivity)
		options = append(options, fmt.Sprintf("%s · última actividad: %s", project.Name, activity))
	}
	return options
}

func formatProjectActivity(activity time.Time) string {
	if activity.IsZero() {
		return "sin actividad"
	}
	return activity.Local().Format("2006-01-02 15:04")
}

func projectTitle(text string) string {
	if viewWidth > 4 {
		return titleStyle.Width(viewWidth - 2).Render(text)
	}
	return titleStyle.Render(text)
}

// renderProjectList renders a scrollable window of the project list
// with [•] / [ ] indicators and spacing so it reads cleanly.
func renderProjectList(p Picker, maxVisible int, w int) string {
	if len(p.Options) == 0 {
		return ""
	}
	if maxVisible <= 0 {
		maxVisible = 5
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

	innerW := w - 4
	if innerW < 20 {
		innerW = 20
	}

	lines := make([]string, 0, (end-start)*2)
	for i := start; i < end; i++ {
		indicator := "[ ] "
		if i == p.Cursor {
			indicator = "[•] "
		}
		itemText := indicator + p.Options[i]
		lines = append(lines, bodyStyle.Width(innerW).Render(itemText))
		if i < end-1 {
			lines = append(lines, "") // Spacing between project items
		}
	}
	return strings.Join(lines, "\n")
}

func (m Model) viewProjectsHub() string {
	pw := panelWidth(m.Width)
	iw := innerWidth(m.Width)

	if m.Projects.Detail && m.selectedProject() != nil {
		proj := *m.selectedProject()
		rawDetail := projectDetails(proj, iw)
		maxH := detailMaxHeight(m.Height, 9)
		scrolled, _ := renderScrollableDetail(rawDetail, m.Projects.DetailOffset, maxH)
		detailBox := panelStyle.Width(pw).Render(scrolled)
		footer := renderFooter([]keyBind{
			{Key: "↑/↓", Label: "desplazar"},
			{Key: "Enter/Esc", Label: "volver a la lista"},
		}, m.Width)
		return renderShell("Detalle de Proyecto: "+proj.Name, m.breadcrumbs(proj.Name), detailBox, footer, m.Width)
	}

	var bodyParts []string
	switch {
	case m.Projects.Loading:
		bodyParts = append(bodyParts, renderCallout("loading", "Consultando proyectos registrados…", m.Width))
	case m.Projects.Err != nil:
		bodyParts = append(bodyParts, renderCallout("error", "No se pudieron leer los proyectos: "+m.Projects.Err.Error(), m.Width))
	case len(m.Projects.Items) == 0:
		bodyParts = append(bodyParts, renderCallout("empty", "No hay proyectos registrados.\nCuando uses pandorx en un workspace, aparecerá aquí.", m.Width))
	default:
		maxVisible := listMaxVisible(m.Height, 12)
		counter := hintStyle.Width(effectiveWidth(m.Width) - 2).Render(
			fmt.Sprintf("Proyectos (%d/%d) · elige uno para ver detalles:", m.Projects.Picker.Cursor+1, len(m.Projects.Items)),
		)
		listBox := panelStyle.Width(pw).Render(renderScrollableList(m.Projects.Picker, maxVisible, m.Width))
		bodyParts = append(bodyParts, counter, "", listBox)
	}

	footer := renderFooter([]keyBind{
		{Key: "↑/↓", Label: "elegir"},
		{Key: "Enter", Label: "ver detalle"},
		{Key: "Esc", Label: "volver"},
	}, m.Width)
	return renderShell("Proyectos registrados (Hub)", m.breadcrumbs(), join(bodyParts...), footer, m.Width)
}

func (m Model) selectedProject() *ProjectSummary {
	index := m.Projects.Picker.Cursor
	if index < 0 || index >= len(m.Projects.Items) {
		return nil
	}
	return &m.Projects.Items[index]
}

func projectDetails(project ProjectSummary, width int) string {
	activity := formatProjectActivity(project.LastActivity)
	latest := "Sin linajes"
	if project.LatestState != "" || project.LatestStatus != "" {
		latest = strings.TrimSpace(project.LatestState + " · " + project.LatestStatus)
	}

	renderLine := func(text string) string {
		if width > 4 {
			return bodyStyle.Width(width).Render(text)
		}
		return body(text)
	}

	lines := []string{
		subtitle("Proyecto: " + project.Name),
		renderLine("ID: " + project.ID),
	}
	if project.WorkspacePath != "" {
		lines = append(lines, renderLine("Workspace: "+project.WorkspacePath))
	}
	lines = append(lines,
		renderLine("Base de datos: "+project.DatabaseStatus),
		renderLine("Ruta DB: "+project.DatabasePath),
		renderLine(fmt.Sprintf("Actividad: %s · linajes: %d · jobs: %d · reciente: %s", activity, project.LineageCount, project.JobCount, latest)),
	)

	if len(project.Decisions) > 0 {
		lines = append(lines, "", subtitle("◈ Decisiones Arquitectónicas Recientes:"))
		for _, d := range project.Decisions {
			prefix := "• "
			if d.Category != "" {
				prefix += "[" + d.Category + "] "
			}
			lines = append(lines, renderLine(prefix+d.Title))
		}
	}

	if len(project.RecentJobs) > 0 {
		lines = append(lines, "", subtitle("◈ Últimas Tareas / Jobs Ejecutados:"))
		for _, j := range project.RecentJobs {
			info := fmt.Sprintf("• [%s] %s (%s/%s): %s", j.State, j.Role, j.Provider, j.Model, j.Task)
			lines = append(lines, renderLine(info))
		}
	}

	if project.Warning != "" {
		lines = append(lines, "", errorText("Advertencia: "+project.Warning))
	}
	return join(lines...)
}
