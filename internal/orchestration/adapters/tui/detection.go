package tui

import (
	"fmt"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// RequirementStatus reports whether a runtime prerequisite (such as npm or npx)
// needed to provision MCP servers or skills is installed on the host PATH.
type RequirementStatus struct {
	Name      string
	Installed bool
}

// Detection is the state of the screen that reports the agents of the
// machine.
type Detection struct {
	// Loading is true while the detection runs.
	Loading bool

	// Results are the agents the machine has.
	Results []agents.Detection

	// Requirements are the runtime prerequisites (e.g. npm, npx) checked
	// alongside the agents so the person sees upfront whether tool
	// provisioning will work.
	Requirements []RequirementStatus

	// Err is the failure of the detection. A machine whose detection fails
	// is a machine the setup cannot describe, not a machine without agents.
	Err error

	// Installing tells the detection that it is the first step of the
	// installation and not a peek at what the machine has.
	Installing bool

	// Selected are the agents the person chose. The configuration is
	// installed in the home of those and only those: a machine with three
	// agents does not get a configuration in the three.
	Selected map[agents.AgentID]bool

	// Cursor is the agent the cursor is on.
	Cursor int
}

// toggle turns the agent under the cursor on or off.
//
// An agent that is not installed cannot be chosen: there is no home to
// write the configuration into.
func (d *Detection) toggle() {
	if d.Cursor < 0 || d.Cursor >= len(d.Results) {
		return
	}
	agent := d.Results[d.Cursor]
	if agent.Status != agents.AgentStatusInstalled {
		return
	}
	if d.Selected == nil {
		d.Selected = map[agents.AgentID]bool{}
	}
	d.Selected[agent.ID] = !d.Selected[agent.ID]
}

// moveCursor walks the list of the agents.
func (d *Detection) moveCursor(delta int) {
	if len(d.Results) == 0 {
		d.Cursor = 0
		return
	}
	d.Cursor += delta
	if d.Cursor < 0 {
		d.Cursor = 0
	}
	if d.Cursor >= len(d.Results) {
		d.Cursor = len(d.Results) - 1
	}
}

// updateDetection handles the messages of the detection screen.
func (m Model) updateDetection(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case detectionMsg:
		m.Detection.Loading = false
		m.Detection.Results = msg.results
		m.Detection.Requirements = detectRequirements()
		m.Detection.Err = msg.err
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "up", "k":
			m.Detection.moveCursor(-1)
			return m, nil
		case "down", "j":
			m.Detection.moveCursor(1)
			return m, nil
		case " ", "space":
			m.Detection.toggle()
			return m, nil
		case "enter":
			if !m.Detection.Installing {
				// The detection is an answer, not a step of the
				// installation: Enter goes back to the menu it came
				// from, the way the hint of the screen says.
				m.popScreen()
				m.Detection = Detection{}
				return m, nil
			}
			// The detection is the first step of the installation: what
			// we install goes into the home of the agents that were
			// found, and the next step is the configuration of each
			// role: how much it explains and who it explains to.
			m.pushScreen(ScreenConfigurations)
			return m, m.configurationsCmd()
		case "esc":
			m.popScreen()
			m.Detection = Detection{}
			return m, nil
		}
	}
	return m, nil
}

// viewDetection renders the detection screen.
func (m Model) viewDetection() string {
	if m.Detection.Loading {
		return join(
			title("pandorx - agentes"),
			"",
			body("Buscando los agentes instalados en esta maquina..."),
		)
	}
	if m.Detection.Err != nil {
		return join(
			title("pandorx - agentes"),
			"",
			errorText(m.Detection.Err.Error()),
			"",
			hint("esc  volver"),
		)
	}

	w := viewWidth - 4
	if w < 40 {
		w = 40
	}

	lines := []string{title("pandorx - agentes"), ""}

	reqs := m.Detection.Requirements
	if len(reqs) == 0 {
		reqs = detectRequirements()
	}
	if len(reqs) > 0 {
		reqLines := []string{bold("Requisitos del sistema (para instalar MCPs y skills):")}
		for _, r := range reqs {
			reqLines = append(reqLines, "  "+requirementLine(r))
		}
		reqsPanel := panelStyle.Width(w).Render(join(reqLines...))
		lines = append(lines, reqsPanel, "")
	}

	var agentLines []string
	if len(m.Detection.Results) == 0 {
		agentLines = append(agentLines, body("No se encontro ningun agente conocido en esta maquina."))
	}
	for i, d := range m.Detection.Results {
		mark := "  "
		if i == m.Detection.Cursor {
			mark = "> "
		}
		agentLines = append(agentLines, mark+agentLine(d, m.Detection.Selected[d.ID]))
	}

	agentsPanel := panelStyle.Width(w).Render(join(agentLines...))
	lines = append(lines, agentsPanel, "")

	if m.Detection.Installing {
		footer := fmt.Sprintf("%s %s   %s %s   %s %s",
			keyCapStyle.Render("[Space]"), hintStyle.Render("elegir"),
			keyCapStyle.Render("[Enter]"), hintStyle.Render("continuar"),
			keyCapStyle.Render("[Esc]"), hintStyle.Render("volver al menu"),
		)
		lines = append(lines, footer)
	} else {
		footer := fmt.Sprintf("%s %s",
			keyCapStyle.Render("[Esc]"), hintStyle.Render("volver al menu"),
		)
		lines = append(lines, footer)
	}
	return join(lines...)
}

// agentLine renders one detected agent with the box that chooses it.
func agentLine(d agents.Detection, selected bool) string {
	box := "[ ]"
	if selected {
		box = "[x]"
	}
	line := box + " " + string(d.ID)
	if d.Version != "" {
		line += "  (" + d.Version + ")"
	}
	if d.Status != agents.AgentStatusInstalled {
		line += "  no instalado"
	}
	return body(line)
}

// detectRequirements collects the unique runtime dependencies declared by
// the builtin skills (e.g. npm, npx) and checks whether each is
// available on PATH.
func detectRequirements() []RequirementStatus {
	seen := map[string]bool{}
	var names []string
	for _, s := range governance.BuiltinSkills() {
		for _, dep := range s.Dependencies {
			if dep != "" && !seen[dep] {
				seen[dep] = true
				names = append(names, dep)
			}
		}
	}
	out := make([]RequirementStatus, 0, len(names))
	for _, name := range names {
		_, err := requirementLookPath(name)
		out = append(out, RequirementStatus{
			Name:      name,
			Installed: err == nil,
		})
	}
	return out
}

// requirementLookPath is replaceable in tests so requirement detection stays hermetic.
var requirementLookPath = exec.LookPath

// requirementLine renders a single runtime prerequisite and its badge on one line.
func requirementLine(r RequirementStatus) string {
	badge := hintStyle.Render("[! No instalado]")
	if r.Installed {
		badge = hintStyle.Render("[✓ Instalado]")
	}
	return bodyStyle.Render(r.Name) + "  " + badge
}
