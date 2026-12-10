package tui

import (
	"context"
	"fmt"
	"sort"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// Skills is the state of the screen that offers the skills.
//
// The skills are a menu too: the person installs the ones that belong to the
// work she does. The ones pandorx recommends start chosen.
//
// The menu is grouped by the role that brings each skill: a skill says what
// "done" means for a kind of task, so it belongs to the roles whose work that
// is. The skills that no role brings are transversal, and they are offered on
// their own.
//
// The screen writes nothing: the choice travels with the model, and the
// installer writes the home of the agents.
type Skills struct {
	manageOnly bool
	// Skills are the skills the catalog holds, in the order they are shown.
	Skills []governance.Skill

	// Groups are the same skills, grouped by the role that brings them, in
	// the order they are shown.
	Groups []SkillGroup

	// Checklist is the list the person chooses from.
	Checklist Checklist
	// Offset is the first skill of the visible window of the list.
	Offset int

	// Loaded is true when the catalog answered: before it answers there is
	// nothing to choose.
	Loaded bool

	// Continuing is true when the person asked to continue before the
	// answer arrived: the screen continues as soon as the answer is there.
	Continuing bool

	// Err is the failure of the last read.
	Err error

	// InstallStatus holds the installation status of each skill, keyed by
	// skill id. It is filled when the catalog answers and is refreshed
	// after an installation.
	InstallStatus map[string]provisioner.ToolStatus

	// InstallingID is the id of the skill currently being installed. While
	// it matches a skill id, that row shows a spinner instead of its badge.
	InstallingID string

	// StatusMsg is a temporary message shown after an install attempt
	// (success or failure). It clears itself after a few seconds.
	StatusMsg string

	// BatchInstalling is true while batch install is in progress.
	BatchInstalling bool

	// BatchProgress tracks the progress of each skill in a batch install.
	BatchProgress []BatchItem
}

// SkillGroup is a set of skills that come together: the skills of a role, or
// the skills that belong to no role.
type SkillGroup struct {
	// Role is the role that brings the skills. It is empty for the
	// transversal ones.
	Role string

	// Title is what the screen shows.
	Title string

	// Skills are the skills of the group, in the order they are shown.
	Skills []governance.Skill
}

// skillsMsg carries the skills to the screen.
type skillsMsg struct {
	skills []governance.Skill
	roles  []governance.AgentProfile
	err    error
}

// skillsCmd installs the skills pandorx ships and reads them, so the screen
// shows the skills the catalog holds and not a list written in the code.
//
// It reads the roles too: they are what says which skill belongs to which
// work, and the screen groups them by that.
func (m Model) skillsCmd() tea.Cmd {
	caps := m.Capabilities
	catalog := m.Catalog
	return func() tea.Msg {
		if caps == nil {
			return skillsMsg{err: fmt.Errorf("no catalog of capabilities is available")}
		}
		if err := caps.SeedSkills(context.Background()); err != nil {
			return skillsMsg{err: err}
		}
		skills, err := caps.ListSkills(context.Background())
		if err != nil {
			return skillsMsg{err: err}
		}
		var roles []governance.AgentProfile
		if catalog != nil {
			roles, err = catalog.List(context.Background())
			if err != nil {
				return skillsMsg{err: err}
			}
		}
		return skillsMsg{skills: skills, roles: roles}
	}
}

// skillsLoaded receives the answer of the catalog.
//
// The answer belongs to this screen and not to the one the person may be on:
// a list that arrives after she left the screen is not handled by another
// screen. The choice she made survives an answer that comes twice.
func (m Model) skillsLoaded(msg skillsMsg) (tea.Model, tea.Cmd) {
	firstLoad := !m.Skills.Loaded || m.Skills.Err != nil
	m.Skills.Skills = msg.skills
	m.Skills.Err = msg.err
	m.Skills.Loaded = true
	m.Skills.Groups = skillGroups(msg.roles, msg.skills)
	m.Skills.Checklist = skillChecklist(m.Skills.Groups, m.Skills.Checklist.Selected)
	if firstLoad && m.capabilityPreset != "" && !m.Skills.manageOnly {
		selectPresetIDs(&m.Skills.Checklist, m.capabilityPreset.Resolve(nil, msg.skills).Skills)
	}
	m.syncSkillsOffset()
	if msg.err != nil {
		// The list did not arrive: the failure is shown, and the screen
		// does not continue past it.
		m.Skills.Continuing = false
		return m, nil
	}
	// Check the installation status of every skill so the screen can show
	// badges next to each one.
	installStatus := make(map[string]provisioner.ToolStatus)
	for _, st := range provisioner.NewService(&capturingCommandRunner{}).CheckStatus(context.Background(), nil, msg.skills) {
		installStatus[st.ID] = st
	}
	m.Skills.InstallStatus = installStatus
	if !m.Skills.Continuing {
		return m, nil
	}
	// The person asked to continue while the list was coming. Apply only
	// after it arrives so the manifest contains the completed choices.
	m.Skills.Continuing = false
	return m.startApplying()
}

// updateSkills handles the keys of the screen of the skills.
func (m Model) updateSkills(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Handle batch progress messages
	if batchMsg, ok := msg.(skillsBatchProgressMsg); ok {
		m.Skills.BatchProgress = batchMsg.items
		if batchMsg.done {
			m.Skills.BatchInstalling = false
			return m.startApplying()
		}
		return m, batchMsg.next
	}
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if msg.String() == "a" && m.CapabilityImporter != nil && m.Skills.Loaded && !m.Skills.BatchInstalling && m.Skills.InstallingID == "" {
			return m.openCapabilityImport(false)
		}
		if !m.Skills.manageOnly && m.chooseCapabilityPreset(msg.String()) {
			return m, nil
		}
		if m.Skills.manageOnly {
			switch msg.String() {
			case " ", "space", "ctrl+a", "ctrl+d", "enter":
				return m, nil
			}
		}
		switch msg.String() {
		case "esc":
			if m.Skills.BatchInstalling {
				return m, nil
			}
			m.popScreen()
			m.Skills = Skills{}
			return m, nil
		case "up", "k":
			m.Skills.Checklist.moveCursor(-1)
			m.syncSkillsOffset()
			return m, nil
		case "down", "j":
			m.Skills.Checklist.moveCursor(1)
			m.syncSkillsOffset()
			return m, nil
		case "pgup":
			m.Skills.Checklist.moveCursor(-m.skillsVisibleItems())
			m.syncSkillsOffset()
			return m, nil
		case "pgdown":
			m.Skills.Checklist.moveCursor(m.skillsVisibleItems())
			m.syncSkillsOffset()
			return m, nil
		case " ", "space":
			m.Skills.Checklist.toggle()
			return m, nil
		case "ctrl+a":
			// Select all skills
			for _, id := range m.Skills.Checklist.IDs {
				m.Skills.Checklist.Selected[id] = true
			}
			return m, nil
		case "ctrl+d":
			// Deselect all skills
			for _, id := range m.Skills.Checklist.IDs {
				m.Skills.Checklist.Selected[id] = false
			}
			return m, nil
		case "i":
			cmd := m.installSkillCmd()
			if cmd == nil {
				return m, nil
			}
			// Resolve the flattened id the same way installSkillCmd does.
			idx := 0
			for _, group := range m.Skills.Groups {
				for _, skill := range group.Skills {
					if idx == m.Skills.Checklist.Cursor {
						m.Skills.InstallingID = skill.ID
					}
					idx++
				}
			}
			return m, cmd
		case "enter":
			if m.Skills.Err != nil {
				// The list did not arrive: the failure is shown, and the
				// screen waits for the person to go back.
				return m, nil
			}
			if !m.Skills.Loaded {
				// The list is still coming: the screen continues when it
				// arrives, and not before.
				m.Skills.Continuing = true
				return m, nil
			}
			return m.startApplying()
		}
	}
	return m, nil
}

// skillsBatchProgressMsg carries progress updates for skills batch install.
type skillsBatchProgressMsg struct {
	items []BatchItem
	done  bool
	next  tea.Cmd
}

// installAllSelectedSkillsCmd returns a command that installs all selected
// skills that are not yet installed.
// It only triggers when InstallStatus is populated (non-nil) so that
// tests and flows that skip status checks still navigate normally.
func (m Model) installAllSelectedSkillsCmd() tea.Cmd {
	if m.Skills.InstallStatus == nil {
		return nil
	}
	var allSkills []governance.Skill
	for _, group := range m.Skills.Groups {
		for _, skill := range group.Skills {
			allSkills = append(allSkills, skill)
		}
	}
	var items []BatchItem
	for _, skill := range allSkills {
		if !m.Skills.Checklist.Selected[skill.ID] {
			continue
		}
		st, ok := m.Skills.InstallStatus[skill.ID]
		if ok && st.Status == provisioner.StatusInstalled {
			continue
		}
		items = append(items, BatchItem{
			ID:     skill.ID,
			Kind:   "skill",
			Status: BatchPending,
		})
	}
	if len(items) == 0 {
		return nil
	}
	m.Skills.BatchProgress = items
	return m.skillsBatchInstallStepCmd(0, allSkills)
}

// skillsBatchInstallStepCmd installs one skill at a time, chaining to the next.
func (m Model) skillsBatchInstallStepCmd(index int, allSkills []governance.Skill) tea.Cmd {
	if index >= len(m.Skills.BatchProgress) {
		return func() tea.Msg {
			return skillsBatchProgressMsg{items: m.Skills.BatchProgress, done: true}
		}
	}
	item := m.Skills.BatchProgress[index]
	if item.Status == BatchDone || item.Status == BatchFailed {
		return m.skillsBatchInstallStepCmd(index+1, allSkills)
	}
	return func() tea.Msg {
		runner := &capturingCommandRunner{}
		svc := provisioner.NewService(runner)
		// Check current status
		statuses := svc.CheckStatus(context.Background(), nil, allSkills)
		for _, ts := range statuses {
			if ts.ID == item.ID {
				if ts.Status == provisioner.StatusInstalled {
					m.Skills.BatchProgress[index].Status = BatchDone
					next := m.skillsBatchInstallStepCmd(index+1, allSkills)
					return skillsBatchProgressMsg{items: m.Skills.BatchProgress, done: false, next: next}
				}
			}
		}
		m.Skills.BatchProgress[index].Status = BatchInstalling
		if err := svc.InstallTool(context.Background(), item.ID, nil, allSkills); err != nil {
			m.Skills.BatchProgress[index].Status = BatchFailed
			m.Skills.BatchProgress[index].Error = err.Error()
			m.Skills.BatchProgress[index].Output = runner.stderr.String() + runner.stdout.String()
		} else {
			m.Skills.BatchProgress[index].Status = BatchDone
			m.Skills.BatchProgress[index].Output = runner.stdout.String()
		}
		next := m.skillsBatchInstallStepCmd(index+1, allSkills)
		return skillsBatchProgressMsg{items: m.Skills.BatchProgress, done: false, next: next}
	}
}

// manifestTargets returns the install choices in stable order.
func (m Model) manifestTargets() agents.ManifestTargets {
	targets := agents.ManifestTargets{Skills: m.SelectedSkills(), MCPServers: m.SelectedMCPServers()}
	for _, role := range m.Configurations.Roles {
		targets.Roles = append(targets.Roles, role.ID)
	}
	for id, chosen := range m.Detection.Selected {
		if chosen {
			targets.Agents = append(targets.Agents, id)
		}
	}
	sort.Slice(targets.Agents, func(i, j int) bool { return targets.Agents[i] < targets.Agents[j] })
	return targets
}

func (m Model) startApplying() (tea.Model, tea.Cmd) {
	// Applying reads the manifest. Save it here so both the ordinary skills
	// screen path and the deferred-catalog path persist the same choices first.
	if m.Manifest != nil {
		if err := m.Manifest.SaveTargets(context.Background(), m.manifestTargets()); err != nil {
			m.Skills.Err = err
			return m, nil
		}
	}

	// Compile pending batch items for selected MCP servers and skills that
	// are not yet installed, so they install in sequence on ScreenApplying.
	var batchItems []BatchItem
	if m.MCPServers.InstallStatus != nil {
		for _, server := range m.MCPServers.Servers {
			if !m.MCPServers.Checklist.Selected[server.ID] {
				continue
			}
			st, ok := m.MCPServers.InstallStatus[server.ID]
			if ok && (st.Status == provisioner.StatusInstalled || st.Status == provisioner.StatusRemote) {
				batchItems = append(batchItems, BatchItem{
					ID:     server.ID,
					Kind:   "mcp_server",
					Status: BatchSkipped,
				})
				continue
			}
			if server.InstallCommand == "" {
				continue
			}
			batchItems = append(batchItems, BatchItem{
				ID:     server.ID,
				Kind:   "mcp_server",
				Status: BatchPending,
			})
		}
	}

	var allSkills []governance.Skill
	for _, group := range m.Skills.Groups {
		for _, skill := range group.Skills {
			allSkills = append(allSkills, skill)
		}
	}
	if m.Skills.InstallStatus != nil {
		for _, skill := range allSkills {
			if !m.Skills.Checklist.Selected[skill.ID] {
				continue
			}
			st, ok := m.Skills.InstallStatus[skill.ID]
			if ok && st.Status == provisioner.StatusInstalled {
				batchItems = append(batchItems, BatchItem{
					ID:     skill.ID,
					Kind:   "skill",
					Status: BatchSkipped,
				})
				continue
			}
			if skill.ProviderMetadata == nil || skill.ProviderMetadata["install"] == "" {
				continue
			}
			batchItems = append(batchItems, BatchItem{
				ID:     skill.ID,
				Kind:   "skill",
				Status: BatchPending,
			})
		}
	}

	m.pushScreen(ScreenApplying)
	m.Applying = Applying{
		Steps:         applyingSteps(m),
		ProgressItems: batchItems,
		Servers:       m.MCPServers.Servers,
		Skills:        allSkills,
	}

	if len(batchItems) > 0 {
		return m, batchInstallSequentialCmd(batchItems, 0, m.MCPServers.Servers, allSkills)
	}
	return m, m.applyCmd()
}

// viewSkills renders the screen of the skills.
func (m Model) viewSkills() string {
	if m.Skills.Err != nil {
		return join(
			title("pandorx - skills"),
			"",
			errorText(m.Skills.Err.Error()),
			"",
			fmt.Sprintf("%s %s", keyCapStyle.Render("[Esc]"), hintStyle.Render("volver")),
		)
	}
	if !m.Skills.Loaded {
		return join(
			title("pandorx - skills"),
			"",
			body("Cargando las skills..."),
			"",
			fmt.Sprintf("%s %s", keyCapStyle.Render("[Esc]"), hintStyle.Render("volver")),
		)
	}

	// Show progress tree when batch installing
	if m.Skills.BatchInstalling {
		return m.viewSkillsBatchProgress()
	}

	if m.Skills.StatusMsg != "" {
		return join(
			title("pandorx - skills"),
			"",
			body(m.Skills.StatusMsg),
			"",
			fmt.Sprintf("%s %s", keyCapStyle.Render("[Esc]"), hintStyle.Render("volver")),
		)
	}

	w := viewWidth - 4
	if w < 36 {
		w = 36
	}

	lines := []string{
		title("pandorx - skills"),
		"",
		body("Las skills que se pueden instalar:"),
		"",
	}
	recommended := recommendedSkills()
	index := 0
	var skillLines []string
	total := len(m.Skills.Checklist.IDs)
	_, start, end := window(m.Skills.Checklist.Cursor, m.Skills.Offset, total, m.skillsVisibleItems())
	if start > 0 {
		skillLines = append(skillLines, subtleStyle.Render(fmt.Sprintf("  ↑ %d más arriba", start)))
	}
	for _, group := range m.Skills.Groups {
		titled := false
		for _, skill := range group.Skills {
			if index < start || index >= end {
				index++
				continue
			}
			if !titled {
				if len(skillLines) > 0 {
					skillLines = append(skillLines, "")
				}
				skillLines = append(skillLines, bold(group.Title))
				titled = true
			}
			mark := "  "
			if index == m.Skills.Checklist.Cursor {
				mark = "> "
			}
			skillLines = append(skillLines, mark+capabilityLine(skill.ID,
				recommended[skill.ID], m.Skills.Checklist.Selected[skill.ID])+" "+installBadge(m.Skills.InstallStatus[skill.ID], m.Skills.InstallingID == skill.ID)+dependencyBadge(m.Skills.InstallStatus[skill.ID].Dependencies))
			if skill.Description != "" {
				skillLines = append(skillLines, subtleStyle.Render("      "+skill.Description))
			}
			index++
		}
	}
	if end < total {
		skillLines = append(skillLines, subtleStyle.Render(fmt.Sprintf("  ↓ %d más abajo", total-end)))
	}
	if total > end-start {
		skillLines = append(skillLines, "", hintStyle.Render(fmt.Sprintf("  %d/%d skills", m.Skills.Checklist.Cursor+1, total)))
	}

	skillsPanel := panelStyle.Width(w).Render(join(skillLines...))
	lines = append(lines, skillsPanel, "")

	footer := fmt.Sprintf("%s %s   %s %s   %s %s   %s %s   %s %s   %s %s",
		keyCapStyle.Render("[Space]"), hintStyle.Render("elegir"),
		keyCapStyle.Render("[Ctrl+a]"), hintStyle.Render("todos"),
		keyCapStyle.Render("[Ctrl+d]"), hintStyle.Render("ninguno"),
		keyCapStyle.Render("[Enter]"), hintStyle.Render("continuar"),
		keyCapStyle.Render("[i]"), hintStyle.Render("instalar"),
		keyCapStyle.Render("[Esc]"), hintStyle.Render("volver"),
	)
	if m.Skills.manageOnly {
		footer = keyFooter("[i]", "instalar", "[Esc]", "volver")
	} else {
		lines = append(lines, hintStyle.Render(capabilityPresetHelp))
		if m.capabilityPreset != "" {
			lines = append(lines, hintStyle.Render("Preset elegido: "+string(m.capabilityPreset)))
		}
	}
	if m.CapabilityImporter != nil {
		lines = append(lines, keyFooter("[a]", "agregar"))
	}
	lines = append(lines, footer)
	return join(lines...)
}

// viewSkillsBatchProgress renders the progress tree during batch installation.
func (m Model) viewSkillsBatchProgress() string {
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}

	doneCount := 0
	failedCount := 0
	for _, item := range m.Skills.BatchProgress {
		switch item.Status {
		case BatchDone:
			doneCount++
		case BatchFailed:
			failedCount++
		}
	}
	total := len(m.Skills.BatchProgress)
	completed := doneCount + failedCount

	lines := []string{
		title("pandorx - instalando skills"),
		"",
		bold(fmt.Sprintf("Instalación por lotes: %d/%d completados (%d ✓, %d !)",
			completed, total, doneCount, failedCount)),
		"",
	}

	var progressLines []string
	for _, item := range m.Skills.BatchProgress {
		var indicator, label string
		var styleFunc func(string) string
		switch item.Status {
		case BatchDone:
			indicator = "✓"
			label = "completado"
			styleFunc = func(s string) string { return successStyle.Render(s) }
		case BatchInstalling:
			indicator = "●"
			label = "instalando..."
			styleFunc = func(s string) string {
				return lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Render(s)
			}
		case BatchFailed:
			indicator = "!"
			label = "falló"
			styleFunc = func(s string) string { return errorStyle.Render(s) }
		default:
			indicator = "○"
			label = "pendiente"
			styleFunc = func(s string) string { return subtleStyle.Render(s) }
		}
		line := indicator + " " + item.ID + " " + styleFunc("["+label+"]")
		progressLines = append(progressLines, body(line))
		if item.Error != "" {
			progressLines = append(progressLines, subtleStyle.Render("      Error: "+item.Error))
		}
	}

	panel := panelStyle.Width(w).Render(join(progressLines...))
	lines = append(lines, panel, "")

	footer := hintStyle.Render("Instalando... espere por favor")
	lines = append(lines, footer)
	return join(lines...)
}

// skillGroups groups the skills by the role that brings them.
//
// A skill that no role declares is transversal: it belongs to the work the
// person does and not to a role, and it is offered in its own group.
//
// A skill that two roles bring appears once, in the group of the first role
// that declares it: the checklist walks the groups, and a name that appears
// twice is a name the person cannot tell apart.
func skillGroups(roles []governance.AgentProfile, skills []governance.Skill) []SkillGroup {
	byID := map[string]governance.Skill{}
	for _, skill := range skills {
		byID[skill.ID] = skill
	}

	groups := []SkillGroup{}
	claimed := map[string]bool{}
	for _, role := range roles {
		group := SkillGroup{Role: role.ID, Title: role.ID}
		for _, id := range role.SkillIDs {
			skill, ok := byID[id]
			if !ok || claimed[id] {
				continue
			}
			claimed[id] = true
			group.Skills = append(group.Skills, skill)
		}
		if len(group.Skills) == 0 {
			continue
		}
		groups = append(groups, group)
	}

	transversal := SkillGroup{Title: "transversales"}
	for _, skill := range skills {
		if !claimed[skill.ID] {
			transversal.Skills = append(transversal.Skills, skill)
		}
	}
	if len(transversal.Skills) > 0 {
		groups = append(groups, transversal)
	}
	return groups
}

// recommendedSkills says which skills pandorx recommends.
//
// The recommendation comes from the definitions pandorx ships: a catalog
// seeded before the flag existed stores nothing to read.
func recommendedSkills() map[string]bool {
	recommended := make(map[string]bool)
	for _, skill := range governance.BuiltinSkills() {
		recommended[skill.ID] = skill.Recommended
	}
	return recommended
}

// skillChecklist builds the checklist of the skills: the ones pandorx
// recommends start chosen.
//
// The order is the order of the groups: the cursor walks what the screen
// shows.
//
// The choice of the person survives a list that arrives again: a skill she
// deselected stays deselected.
func skillChecklist(groups []SkillGroup, chosen map[string]bool) Checklist {
	ids := make([]string, 0)
	recommended := recommendedSkills()
	for _, group := range groups {
		for _, skill := range group.Skills {
			ids = append(ids, skill.ID)
		}
	}
	list := newChecklist(ids, recommended)
	for id, was := range chosen {
		if _, there := list.Selected[id]; there {
			list.Selected[id] = was
		}
	}
	return list
}

// SelectedSkills returns the identifiers of the skills the person chose.
//
// The choice travels with the model: the installer reads it when it writes
// the home of the agents.
func (m Model) SelectedSkills() []string {
	return m.Skills.Checklist.chosen()
}

// installSkillCmd installs the skill under the cursor if it is missing.
func (m Model) installSkillCmd() tea.Cmd {
	var skillID string
	var allSkills []governance.Skill
	for _, group := range m.Skills.Groups {
		for _, skill := range group.Skills {
			allSkills = append(allSkills, skill)
		}
	}
	if m.Skills.Checklist.Cursor < 0 || m.Skills.Checklist.Cursor >= len(allSkills) {
		return nil
	}
	skill := allSkills[m.Skills.Checklist.Cursor]
	skillID = skill.ID
	if st, ok := m.Skills.InstallStatus[skillID]; ok && st.Status == provisioner.StatusInstalled {
		return nil
	}
	return func() tea.Msg {
		_ = skillID
		runner := &capturingCommandRunner{}
		svc := provisioner.NewService(runner)
		// Rebuild the full server list for context (empty here since we only
		// install skills).
		if err := svc.InstallTool(context.Background(), skillID, nil, allSkills); err != nil {
			return installMsg{id: skillID, kind: "skill", err: err}
		}
		statuses := svc.CheckStatus(context.Background(), nil, allSkills)
		return installMsg{id: skillID, kind: "skill", statuses: statuses}
	}
}

// skillsVisibleItems is how many skills the list shows at once, so the
// panel fits in the terminal instead of overflowing it.
func (m Model) skillsVisibleItems() int {
	if m.Height <= 0 {
		return 5
	}
	return max(3, min(6, (m.Height-14)/3))
}

// syncSkillsOffset keeps the cursor inside the visible window.
func (m *Model) syncSkillsOffset() {
	m.Skills.Offset, _, _ = window(m.Skills.Checklist.Cursor, m.Skills.Offset, len(m.Skills.Checklist.IDs), m.skillsVisibleItems())
}
