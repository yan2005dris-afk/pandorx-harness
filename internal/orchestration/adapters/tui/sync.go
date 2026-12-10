package tui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// Syncing is the state of the screen that synchronizes installed agents.
type Syncing struct {
	// Steps are the things the sync did.
	Steps []string

	// Report is what the sync published, and what it left alone.
	Report *apply_skills.SyncReport

	// Err is the failure of the last sync.
	Err error
}

// syncMsg carries the result of the sync to the model.
type syncMsg struct {
	report *apply_skills.SyncReport
	err    error
}

// syncCmd synchronizes the configurations of already-installed agents.
//
// The sync reads the manifest and writes where the agents read, so it
// runs in a command and not in the update: a screen that blocks the
// terminal while it does it is a screen that looks frozen.
func (m Model) syncCmd() tea.Cmd {
	syncer := m.Syncer
	if syncer == nil {
		return nil
	}
	return func() tea.Msg {
		report, err := syncer.Sync(context.Background())
		return syncMsg{report: report, err: err}
	}
}

// updateSyncing handles the result of the sync.
//
// The screen says what was synchronized and what was not, with the reason:
// a person who cannot see what happened in the home of their agents is a
// person who has to go and look.
func (m Model) updateSyncing(msg syncMsg) (tea.Model, tea.Cmd) {
	m.Syncing.Report = msg.report
	if msg.err != nil {
		m.Syncing.Err = msg.err
		return m, nil
	}
	m.Syncing.Steps = syncSteps(msg.report)
	return m, nil
}

// updateSyncingKeys handles the messages of the syncing screen.
func (m Model) updateSyncingKeys(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "enter":
		m.Screen = ScreenComplete
		m.Previous = ScreenSyncing
		return m, nil
	case "esc":
		m.Screen = ScreenMenu
		m.Previous = ScreenSyncing
		return m, nil
	}
	return m, nil
}

// syncSteps lists what the sync published, per agent, and what it left
// alone.
func syncSteps(report *apply_skills.SyncReport) []string {
	steps := make([]string, 0, len(report.AgentsUpdated)+len(report.Skipped))
	for _, agent := range report.AgentsUpdated {
		steps = append(steps, fmt.Sprintf("Agente %s sincronizado", agent))
	}
	for _, file := range report.FilesWritten {
		steps = append(steps, fmt.Sprintf("  archivo: %s", file))
	}
	for _, skipped := range report.Skipped {
		who := string(skipped.Agent)
		if skipped.Skill != "" {
			who = who + "/" + skipped.Skill
		}
		steps = append(steps, fmt.Sprintf("%s: no se sincronizó (%s)", who, skipped.Reason))
	}
	return steps
}

// viewSyncing renders the syncing screen.
func (m Model) viewSyncing() string {
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}

	lines := []string{title("pandorx - sincronización de agentes"), ""}
	var stepLines []string
	if len(m.Syncing.Steps) == 0 && m.Syncing.Err == nil {
		stepLines = append(stepLines, body("Sincronizando agentes instalados..."))
	}
	for _, step := range m.Syncing.Steps {
		stepLines = append(stepLines, body(step))
	}

	if len(stepLines) > 0 {
		syncPanel := panelStyle.Width(w).Render(join(stepLines...))
		lines = append(lines, syncPanel, "")
	}

	if m.Syncing.Err != nil {
		lines = append(lines, errorText(m.Syncing.Err.Error()), "")
	}

	footer := fmt.Sprintf("%s %s   %s %s",
		keyCapStyle.Render("[Enter]"), hintStyle.Render("siguiente"),
		keyCapStyle.Render("[Esc]"), hintStyle.Render("menu"),
	)
	lines = append(lines, footer)
	return join(lines...)
}
