package tui

import (
	"context"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// Configurations is the state of the screen that shows the roles that are
// going to be installed and how the person wants to be explained to.
//
// The level is one choice and not one per role: the person talks to the
// orchestrator and to nobody else, so the level is the one the orchestrator
// uses with them. The roles that report to the orchestrator keep their own
// level - what they write is a report, and a report is always complete.
type Configurations struct {
	// Roles are the roles the catalog holds.
	Roles []governance.AgentProfile

	// Level is the radio of the levels: the cursor is the choice.
	Level Picker

	// Choice is the level the cursor is on.
	Choice governance.ExplanationLevel

	// Err is the failure of the last read or write.
	Err error
}

// explanationLevels are the levels of the scale, from the least to the most.
var explanationLevels = []governance.ExplanationLevel{
	governance.ExplanationWhy,
	governance.ExplanationContext,
	governance.ExplanationDetailed,
}

// levelLabels are the names of the levels, the way the person reads them.
var levelLabels = map[governance.ExplanationLevel]string{
	governance.ExplanationWhy:      "el porque",
	governance.ExplanationContext:  "con contexto",
	governance.ExplanationDetailed: "detallado",
}

// levelMeanings say what each level means, for the person that does not know
// the orchestration. The bottom of the scale is still an explanation: the reason of
// a decision, never silence.
var levelMeanings = map[governance.ExplanationLevel]string{
	governance.ExplanationWhy:      "la decision y el motivo, sin las definiciones",
	governance.ExplanationContext:  "la decision, el motivo y la definicion cuando aporta",
	governance.ExplanationDetailed: "todo lo relevante, paso a paso",
}

// audienceLabels say who each role explains to: the person, or the agent that
// delegated the work.
var audienceLabels = map[governance.Audience]string{
	governance.AudiencePerson: "habla con la persona",
	governance.AudienceAgent:  "reporta al orquestador",
}

// configurationsMsg carries the roles to the screen.
type configurationsMsg struct {
	roles []governance.AgentProfile
	err   error
}

// configurationsCmd installs the roles pandorx ships and reads them, so the
// screen shows the roles the catalog holds and not a list written in the code.
func (m Model) configurationsCmd() tea.Cmd {
	catalog := m.Catalog
	return func() tea.Msg {
		if catalog == nil {
			return configurationsMsg{err: fmt.Errorf("no catalog is available")}
		}
		if _, err := catalog.Seed(context.Background()); err != nil {
			return configurationsMsg{err: err}
		}
		roles, err := catalog.List(context.Background())
		return configurationsMsg{roles: roles, err: err}
	}
}

// orderedRoles puts the roles of the state machine first, in the order the
// flow runs them, and the rest after them.
//
// The catalog hands the roles in the order it stores them, which is the
// alphabetical one: a screen that showed the implementer before the
// orchestrator would hide the order the roles run in.
func orderedRoles(roles []governance.AgentProfile) []governance.AgentProfile {
	ordered := make([]governance.AgentProfile, 0, len(roles))
	for _, id := range modelRoles {
		for _, role := range roles {
			if role.ID == id {
				ordered = append(ordered, role)
			}
		}
	}
	for _, role := range roles {
		if !isModelRole(role.ID) {
			ordered = append(ordered, role)
		}
	}
	return ordered
}

// isModelRole reports whether the role is one of the roles of the state
// machine.
func isModelRole(id string) bool {
	for _, role := range modelRoles {
		if role == id {
			return true
		}
	}
	return false
}

// levelOptions are the entries of the radio, in the order of the scale.
func levelOptions() []string {
	options := make([]string, 0, len(explanationLevels))
	for _, level := range explanationLevels {
		options = append(options, levelLabels[level])
	}
	return options
}

// defaultChoice is the level the radio starts on: the one the roles that
// talk to the person already have.
func (c Configurations) defaultChoice() governance.ExplanationLevel {
	for _, role := range c.Roles {
		if role.EffectiveAudience() == governance.AudiencePerson {
			return role.EffectiveExplanation()
		}
	}
	return governance.DefaultExplanationLevel
}

// moveChoice moves the radio along the scale.
func (c *Configurations) moveChoice(delta int) {
	c.Level.Move(delta)
	if c.Level.Cursor < 0 || c.Level.Cursor >= len(explanationLevels) {
		return
	}
	c.Choice = explanationLevels[c.Level.Cursor]
}

// saveChoice writes the level the person chose in the profile of the roles
// that talk to them.
//
// The roles that report to the orchestrator keep their own level: the person
// does not choose how a report is written, and the orchestrator is the one
// that turns the report into an explanation at the level the person asked
// for.
func (m Model) saveChoice() error {
	if m.Catalog == nil {
		return fmt.Errorf("no catalog is available")
	}
	for _, role := range m.Configurations.Roles {
		if role.EffectiveAudience() != governance.AudiencePerson {
			continue
		}
		if m.Configurations.Choice == role.EffectiveExplanation() {
			// The choice is the one the role already had: the profile is
			// left as it is.
			continue
		}
		role.Explanation = m.Configurations.Choice
		if err := m.Catalog.UpdateRole(context.Background(), role); err != nil {
			return err
		}
	}
	return nil
}

// updateConfigurations handles the messages of the screen of the
// configurations.
func (m Model) updateConfigurations(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case configurationsMsg:
		m.Configurations.Roles = orderedRoles(msg.roles)
		m.Configurations.Err = msg.err
		m.Configurations.Level = Picker{Options: levelOptions()}
		m.Configurations.Choice = m.Configurations.defaultChoice()
		for i, level := range explanationLevels {
			if level == m.Configurations.Choice {
				m.Configurations.Level.Cursor = i
				break
			}
		}
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "esc":
			m.popScreen()
			m.Configurations = Configurations{}
			return m, nil
		case "up", "k":
			m.Configurations.moveChoice(-1)
			return m, nil
		case "down", "j":
			m.Configurations.moveChoice(1)
			return m, nil
		case "enter":
			if err := m.saveChoice(); err != nil {
				m.Configurations.Err = err
				return m, nil
			}
			// The configurations are decided: the next step offers the
			// MCP servers the machine can have, and the one after that
			// the skills. The models are not here: the installation
			// does not ask for credentials.
			m.pushScreen(ScreenMCPServers)
			return m, m.mcpServersCmd()
		}
	}
	return m, nil
}

// viewConfigurations renders the screen of the configurations.
func (m Model) viewConfigurations() string {
	if m.Configurations.Err != nil {
		return join(
			title("pandorx - configuraciones"),
			"",
			errorText(m.Configurations.Err.Error()),
			"",
			hint("esc  volver"),
		)
	}

	w := viewWidth - 4
	if w < 40 {
		w = 40
	}

	// 1. Roles panel
	roleLines := []string{subtitle("Los roles que se instalan:"), ""}
	for _, role := range m.Configurations.Roles {
		header := fmt.Sprintf("  %s   %s", bold(role.ID), badgeStyle.Render(audienceLabels[role.EffectiveAudience()]))
		roleLines = append(roleLines, header)
		if role.Description != "" {
			desc := subtleStyle.Render("      " + role.Description)
			roleLines = append(roleLines, desc)
		}
	}
	rolesContent := panelStyle.Width(w).Render(join(roleLines...))

	// 2. Explanation level radio panel
	levelLines := []string{subtitle("Como queres que te explique la IA:"), ""}
	for i, level := range explanationLevels {
		isSelected := i == m.Configurations.Level.Cursor
		radio := "( )"
		marker := "  "
		label := levelLabels[level]
		meaning := levelMeanings[level]

		if isSelected {
			radio = "(•)"
			marker = "> "
			line := fmt.Sprintf("%s%s %s   %s", marker, radio, bold(label), subtleStyle.Render(meaning))
			levelLines = append(levelLines, line)
		} else {
			line := fmt.Sprintf("%s%s %s   %s", marker, radio, label, subtleStyle.Render(meaning))
			levelLines = append(levelLines, line)
		}
	}
	levelsContent := panelStyle.Width(w).Render(join(levelLines...))

	// 3. Keybinds chips footer
	footer := fmt.Sprintf("%s %s   %s %s   %s %s",
		keyCapStyle.Render("[↑/↓]"), hintStyle.Render("opcion"),
		keyCapStyle.Render("[Enter]"), hintStyle.Render("continuar"),
		keyCapStyle.Render("[Esc]"), hintStyle.Render("atras"),
	)

	return join(
		title("pandorx - configuraciones"),
		"",
		rolesContent,
		"",
		levelsContent,
		"",
		footer,
	)
}
