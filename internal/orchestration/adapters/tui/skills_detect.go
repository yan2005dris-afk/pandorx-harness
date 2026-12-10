package tui

import (
	"context"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// detectPhase is the step of the "Detect loose skills" screen.
type detectPhase int

const (
	// detectScanning runs the dry-run scan.
	detectScanning detectPhase = iota
	// detectReview lists what the scan found and lets the person choose.
	detectReview
	// detectResult shows what the real harvest did.
	detectResult
)

// foundSkill is one skill the scan found.
type foundSkill struct {
	ID      string
	Agent   agents.AgentID
	Path    string
	New     bool
	Checked bool
}

// SkillsDetect is the state of the "Detect loose skills" screen.
type SkillsDetect struct {
	Phase   detectPhase
	Running bool
	Found   []foundSkill
	Cursor  int
	Offset  int
	Results []string
	Err     string
}

// skillsDetectScanMsg carries the result of the dry-run scan.
type skillsDetectScanMsg struct {
	report *apply_skills.HarvestReport
	err    error
}

// skillsDetectRunMsg carries the result of the real harvest.
type skillsDetectRunMsg struct {
	report *apply_skills.HarvestReport
	err    error
}

// harvestCmd runs the harvest off the update loop.
func harvestCmd(h Harvester, req apply_skills.HarvestRequest, wrap func(*apply_skills.HarvestReport, error) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		report, err := h.Harvest(context.Background(), req)
		return wrap(report, err)
	}
}

// openSkillsDetect starts the scan.
func (m Model) openSkillsDetect() (tea.Model, tea.Cmd) {
	m.pushScreen(ScreenSkillsDetect)
	m.SkillsDetect = SkillsDetect{Phase: detectScanning, Running: true}
	if m.Harvester == nil {
		m.SkillsDetect = SkillsDetect{Phase: detectReview, Err: "Harvest is not available."}
		return m, nil
	}
	return m, harvestCmd(m.Harvester, apply_skills.HarvestRequest{DryRun: true},
		func(r *apply_skills.HarvestReport, err error) tea.Msg { return skillsDetectScanMsg{r, err} })
}

// skillsDetectScanned turns the scan into the review list.
func (m Model) skillsDetectScanned(msg skillsDetectScanMsg) (tea.Model, tea.Cmd) {
	if m.Screen != ScreenSkillsDetect || m.SkillsDetect.Phase != detectScanning {
		return m, nil
	}
	d := SkillsDetect{Phase: detectReview}
	if msg.err != nil {
		d.Err = "Scan failed: " + msg.err.Error()
	} else if msg.report != nil {
		seen := map[string]bool{}
		for _, s := range msg.report.Centralized {
			if seen[s.ID] {
				continue
			}
			seen[s.ID] = true
			d.Found = append(d.Found, foundSkill{
				ID: s.ID, Agent: s.FromAgent, Path: s.SourcePath,
				New: !s.Existed, Checked: !s.Existed,
			})
		}
	}
	m.SkillsDetect = d
	return m, nil
}

// detectActionWord maps the action a skill ended with onto the word the
// screen shows.
func detectActionWord(action string) string {
	switch action {
	case "centralized", "symlinked", "would_centralize":
		return skillsCentralized
	case "already_symlinked":
		return skillsAlreadyCentral
	default:
		return action
	}
}

// skillsDetectRan shows the outcome of each skill and reloads the catalog.
func (m Model) skillsDetectRan(msg skillsDetectRunMsg) (tea.Model, tea.Cmd) {
	if m.Screen != ScreenSkillsDetect || m.SkillsDetect.Phase != detectResult {
		return m, nil
	}
	m.SkillsDetect.Running = false
	if msg.err != nil {
		m.SkillsDetect.Err = "Harvest failed: " + msg.err.Error()
		return m, nil
	}
	m.SkillsDetect.Err = ""
	var lines []string
	if msg.report != nil {
		for _, s := range msg.report.Centralized {
			lines = append(lines, success(fmt.Sprintf("%s  %s", s.ID, detectActionWord(s.Action))))
		}
		for _, s := range msg.report.Skipped {
			lines = append(lines, errorText(fmt.Sprintf("%s  %s: %s", s.Skill, skillsSkipped, s.Reason)))
		}
	}
	m.SkillsDetect.Results = lines
	return m, m.skillsReloadCmd()
}

// updateSkillsDetect handles the keys of the screen.
func (m Model) updateSkillsDetect(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	d := &m.SkillsDetect
	if key.String() == "esc" {
		m.popScreen()
		return m, nil
	}
	switch d.Phase {
	case detectReview:
		switch key.String() {
		case "up", "k":
			if d.Cursor > 0 {
				d.Cursor--
			}
		case "down", "j":
			if d.Cursor < len(d.Found)-1 {
				d.Cursor++
			}
		case " ":
			if d.Cursor < len(d.Found) {
				d.Found[d.Cursor].Checked = !d.Found[d.Cursor].Checked
				d.Err = ""
			}
		case "a":
			all := true
			for _, f := range d.Found {
				all = all && f.Checked
			}
			for i := range d.Found {
				d.Found[i].Checked = !all
			}
		case "enter":
			if len(d.Found) == 0 {
				m.popScreen()
				return m, nil
			}
			var only []string
			for _, f := range d.Found {
				if f.Checked {
					only = append(only, f.ID)
				}
			}
			if len(only) == 0 {
				d.Err = "Select at least one skill (space), or press esc to cancel."
				return m, nil
			}
			d.Phase, d.Running, d.Err = detectResult, true, ""
			return m, harvestCmd(m.Harvester, apply_skills.HarvestRequest{Only: only},
				func(r *apply_skills.HarvestReport, err error) tea.Msg { return skillsDetectRunMsg{r, err} })
		}
	case detectResult:
		if key.String() == "enter" && !d.Running {
			m.popScreen()
		}
	}
	d.Offset, _, _ = window(d.Cursor, d.Offset, len(d.Found), m.visibleRows())
	return m, nil
}

// viewSkillsDetect renders the screen.
func (m Model) viewSkillsDetect() string {
	d := m.SkillsDetect
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}
	var lines []string
	switch {
	case d.Phase == detectScanning && d.Running:
		lines = append(lines, title(skillsDetectTitle), "", panelStyle.Width(w).Render(subtleStyle.Render(skillsDetectScanning)), "", keyFooter("[Esc]", "volver"))
	case d.Phase == detectReview:
		lines = append(lines, title(skillsDetectTitle), "", body(skillsDetectPrompt), "", panelStyle.Width(w).Render(join(m.viewDetectReview()...)), "", keyFooter(
			"[↑/↓]", "elegir",
			"[Space]", "marcar",
			"[A]", "todas",
			"[Enter]", "continuar",
			"[Esc]", "volver",
		))
	case d.Phase == detectResult:
		lines = append(lines, title(skillsDetectTitle), "", panelStyle.Width(w).Render(join(m.viewDetectResult()...)), "", keyFooter(
			"[Enter]", "continuar",
			"[Esc]", "volver",
		))
	}
	return join(lines...)
}

func (m Model) viewDetectReview() []string {
	d := m.SkillsDetect
	var lines []string
	if d.Err != "" {
		lines = append(lines, errorText(d.Err))
	}
	if len(d.Found) == 0 {
		if d.Err == "" {
			lines = append(lines, subtleStyle.Render(skillsNoLooseSkills))
		}
		return lines
	}
	idW := 0
	for _, f := range d.Found {
		if n := len(f.ID); n > idW {
			idW = n
		}
	}
	width := rowWidth()
	size := m.visibleRows()
	_, start, end := window(d.Cursor, d.Offset, len(d.Found), size)
	for i := start; i < end; i++ {
		f := d.Found[i]
		status := skillsCentralized
		if f.New {
			status = skillsNew
		}
		source := string(f.Agent)
		if source == "" {
			source = "shared"
		}
		prefix := fmt.Sprintf("%s %s  %s  %s  ", checkbox(f.Checked), padRight(f.ID, idW), status, source)
		text := prefix + fitWidth(f.Path, width-2-lipgloss.Width(prefix))
		lines = append(lines, renderRow(i == d.Cursor, false, text, width))
	}
	lines = append(lines, "", hintStyle.Render(fmt.Sprintf("%d/%d", d.Cursor+1, len(d.Found))))
	return lines
}

func (m Model) viewDetectResult() []string {
	d := m.SkillsDetect
	if d.Running {
		return []string{subtleStyle.Render(skillsDetectRunning)}
	}
	var lines []string
	if d.Err != "" {
		lines = append(lines, errorText(d.Err))
	}
	if len(d.Results) == 0 && d.Err == "" {
		lines = append(lines, subtleStyle.Render(skillsNothingCentralized))
	}
	lines = append(lines, d.Results...)
	return append(lines, "", hintStyle.Render("[Enter] continuar   [Esc] volver"))
}
