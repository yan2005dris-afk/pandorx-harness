package tui

import (
	"context"
	"fmt"
	"sort"

	tea "github.com/charmbracelet/bubbletea"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// SkillsAgents is the state of the "Skills by agent" screens: the agent list
// and, one level down, the skills of the chosen agent.
type SkillsAgents struct {
	Loaded bool
	Agents []agents.AgentID
	Skills []governance.Skill

	// Cursor and Offset belong to the list on screen: the agents, or the
	// skills when Current is set.
	Cursor int
	Offset int

	// AgentCursor remembers the agent list cursor while a detail is open.
	AgentCursor int

	// Current is the agent whose skills are shown; empty on the agent list.
	Current agents.AgentID

	// Draft is the checked set of the open agent.
	Draft map[string]bool

	// Dirty is true when Draft differs from what was saved.
	Dirty bool

	// Warned is true after the first esc on unsaved changes.
	Warned bool

	// Status is the status line.
	Status string
}

// skillsAgentsLoadedMsg carries what the screen reads when it opens.
type skillsAgentsLoadedMsg struct {
	agents  []agents.AgentID
	skills  []governance.Skill
	targets agents.ManifestTargets
	err     error
}

// skillsAgentsSyncedMsg carries the result of the sync after a save.
type skillsAgentsSyncedMsg struct {
	saved string
	err   error
}

// setSkills replaces the rows and keeps the cursor valid.
func (s *SkillsAgents) setSkills(skills []governance.Skill) {
	s.Skills = skills
	if s.Current != "" && s.Cursor >= len(skills) {
		s.Cursor = max(len(skills)-1, 0)
	}
}

// openSkillsAgents opens the agent list and loads its data.
func (m Model) openSkillsAgents() (tea.Model, tea.Cmd) {
	m.pushScreen(ScreenSkillsAgents)
	m.SkillsAgents = SkillsAgents{}
	caps, detector, manifest := m.Capabilities, m.Detect, m.Manifest
	return m, func() tea.Msg {
		var out skillsAgentsLoadedMsg
		if loader, ok := manifest.(TargetsLoader); ok {
			targets, err := loader.LoadTargets(context.Background())
			if err != nil {
				return skillsAgentsLoadedMsg{err: err}
			}
			out.targets = targets
		}
		if caps != nil {
			skills, err := caps.ListSkills(context.Background())
			if err != nil {
				return skillsAgentsLoadedMsg{err: err}
			}
			out.skills = skills
		}
		if detector != nil {
			results, err := detector.Detect(context.Background(), nil)
			if err != nil {
				return skillsAgentsLoadedMsg{err: err}
			}
			for _, r := range results {
				if r.Status == agents.AgentStatusInstalled {
					out.agents = append(out.agents, r.ID)
				}
			}
		}
		return out
	}
}

// skillsAgentsLoaded fills the screen.
func (m Model) skillsAgentsLoaded(msg skillsAgentsLoadedMsg) (tea.Model, tea.Cmd) {
	if m.Screen != ScreenSkillsAgents {
		return m, nil
	}
	s := SkillsAgents{Loaded: true}
	if msg.err != nil {
		s.Status = "Could not load: " + msg.err.Error()
	} else {
		m.Targets = msg.targets
		s.Agents, s.Skills = msg.agents, msg.skills
	}
	m.SkillsAgents = s
	return m, nil
}

// openAgent shows the skills of one agent.
func (m *Model) openAgent(id agents.AgentID) {
	s := &m.SkillsAgents
	s.AgentCursor = s.Cursor
	s.Current = id
	s.Draft = assignedSet(m.Targets, id)
	s.Cursor, s.Offset = 0, 0
	s.Dirty, s.Warned, s.Status = false, false, ""
}

// closeAgent returns to the agent list.
func (m *Model) closeAgent() {
	s := &m.SkillsAgents
	s.Current = ""
	s.Draft = nil
	s.Cursor, s.Offset = s.AgentCursor, 0
	s.Dirty, s.Warned, s.Status = false, false, ""
}

// updateSkillsAgents handles the keys of both levels.
func (m Model) updateSkillsAgents(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	s := &m.SkillsAgents
	if key.String() == "esc" {
		switch {
		case s.Current == "":
			m.popScreen()
		case s.Dirty && !s.Warned:
			s.Warned = true
			s.Status = hint("Cambios sin guardar: esc de nuevo descarta, s guarda.")
		default:
			m.closeAgent()
		}
		return m, nil
	}
	s.Warned = false
	total := len(s.Agents)
	if s.Current != "" {
		total = len(s.Skills)
	}
	switch key.String() {
	case "up", "k":
		if s.Cursor > 0 {
			s.Cursor--
		}
	case "down", "j":
		if s.Cursor < total-1 {
			s.Cursor++
		}
	case "enter":
		if s.Current == "" && s.Cursor < len(s.Agents) {
			m.openAgent(s.Agents[s.Cursor])
		}
	case " ":
		if s.Current != "" && s.Cursor < len(s.Skills) {
			id := s.Skills[s.Cursor].ID
			s.Draft[id] = !s.Draft[id]
			s.Dirty = true
			s.Status = ""
		}
	case "s":
		if s.Current != "" {
			return m.saveAgentSkills()
		}
	}
	s.Offset, _, _ = window(s.Cursor, s.Offset, total, m.visibleRows())
	return m, nil
}

// saveAgentSkills records the skills of the open agent and runs the sync.
func (m Model) saveAgentSkills() (tea.Model, tea.Cmd) {
	s := &m.SkillsAgents
	var list []string
	for id, on := range s.Draft {
		if on {
			list = append(list, id)
		}
	}
	sort.Strings(list)

	targets := m.Targets
	targets.AgentSkills = make(map[agents.AgentID][]string, len(m.Targets.AgentSkills)+1)
	for id, skills := range m.Targets.AgentSkills {
		targets.AgentSkills[id] = skills
	}
	targets.AgentSkills[s.Current] = list
	known := false
	for _, a := range targets.Agents {
		known = known || a == s.Current
	}
	if !known {
		targets.Agents = append(append([]agents.AgentID(nil), targets.Agents...), s.Current)
	}
	if m.Manifest != nil {
		if err := m.Manifest.SaveTargets(context.Background(), targets); err != nil {
			s.Status = "Could not save: " + err.Error()
			return m, nil
		}
	}
	m.Targets = targets
	s.Dirty = false
	saved := fmt.Sprintf(skillsSavedStatus, len(list), s.Current)
	s.Status = success(saved)
	syncer := m.Syncer
	if syncer == nil {
		return m, nil
	}
	s.Status = success(saved + "; sincronizando...")
	return m, func() tea.Msg {
		_, err := syncer.Sync(context.Background())
		return skillsAgentsSyncedMsg{saved: saved, err: err}
	}
}

// skillsAgentsSynced reports the sync on the status line.
func (m Model) skillsAgentsSynced(msg skillsAgentsSyncedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.SkillsAgents.Status = errorText(msg.saved + ", pero fallo la sincronizacion: " + msg.err.Error())
	} else {
		m.SkillsAgents.Status = success(msg.saved)
	}
	return m, nil
}

// viewSkillsAgents renders both levels.
func (m Model) viewSkillsAgents() string {
	s := m.SkillsAgents
	if !s.Loaded {
		return join(
			title(skillsAgentsTitle),
			"",
			body("Cargando skills y agentes..."),
			"",
			fmt.Sprintf("%s %s", keyCapStyle.Render("[Esc]"), hintStyle.Render("volver")),
		)
	}
	if s.Current == "" {
		return m.viewAgentList()
	}
	return m.viewAgentSkills()
}

func (m Model) viewAgentList() string {
	s := m.SkillsAgents
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}
	lines := []string{title(skillsAgentsTitle), "", body(skillsAgentsPrompt), ""}
	var rows []string
	if len(s.Agents) == 0 {
		rows = append(rows, subtleStyle.Render("No se encontro ningun agente instalado."))
	}
	idW := 0
	for _, a := range s.Agents {
		idW = max(idW, len(a))
	}
	width := rowWidth()
	_, start, end := window(s.Cursor, s.Offset, len(s.Agents), m.visibleRows())
	for i := start; i < end; i++ {
		n := 0
		for _, on := range assignedSet(m.Targets, s.Agents[i]) {
			if on {
				n++
			}
		}
		text := fmt.Sprintf(skillsAssignedCount, padRight(string(s.Agents[i]), idW), n)
		rows = append(rows, renderRow(i == s.Cursor, false, text, width))
	}
	lines = append(lines, panelStyle.Width(w).Render(join(rows...)), "")

	if s.Status != "" {
		lines = append(lines, "", errorText(s.Status))
	}
	if len(s.Agents) > 0 {
		lines = append(lines, "", hint(fmt.Sprintf("%d/%d", s.Cursor+1, len(s.Agents))))
	}
	lines = append(lines, "", keyFooter(
		"[↑/↓]", "elegir",
		"[Enter]", "abrir",
		"[Esc]", "volver",
	))
	return join(lines...)
}

func (m Model) viewAgentSkills() string {
	s := m.SkillsAgents
	head := title(fmt.Sprintf("pandorx - "+skillsAgentDetail, string(s.Current)))
	if s.Dirty {
		head += " " + hintStyle.Render(skillsUnsavedMarker)
	}
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}
	lines := []string{head, ""}
	var rows []string
	if len(s.Skills) == 0 {
		rows = append(rows, subtleStyle.Render("No hay skills en el catalogo. Detectar skills sueltas primero."))
	}
	idW := 0
	for _, k := range s.Skills {
		idW = max(idW, len(k.ID))
	}
	width := rowWidth()
	_, start, end := window(s.Cursor, s.Offset, len(s.Skills), m.visibleRows())
	for i := start; i < end; i++ {
		on := s.Draft[s.Skills[i].ID]
		text := checkbox(on) + " " + padRight(s.Skills[i].ID, idW)
		rows = append(rows, renderRow(i == s.Cursor, on, text, width))
	}
	if len(s.Skills) > 0 {
		rows = append(rows, "", hintStyle.Render(fmt.Sprintf("%d/%d", s.Cursor+1, len(s.Skills))))
	}
	lines = append(lines, panelStyle.Width(w).Render(join(rows...)), "")
	if s.Status != "" {
		lines = append(lines, "", s.Status)
	}
	footer := keyFooter(
		"[↑/↓]", "elegir",
		"[Space]", "marcar",
		"[S]", "guardar y sincronizar",
		"[Esc]", "volver",
	)
	lines = append(lines, "", footer)
	return join(lines...)
}
