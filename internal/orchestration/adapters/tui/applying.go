package tui

import (
	"context"
	"errors"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// BatchStatus tracks the installation state of a single component in a batch.
type BatchStatus int

const (
	BatchPending BatchStatus = iota
	BatchInstalling
	BatchDone
	BatchFailed
	BatchSkipped
)

// BatchItem holds the progress of one component being installed in a batch.
type BatchItem struct {
	ID     string
	Kind   string // "mcp_server" or "skill"
	Status BatchStatus
	Output string // captured stdout/stderr
	Error  string
}

// Applying is the state of the screen that says what the setup wrote.
type Applying struct {
	// Steps are the things the setup did.
	Steps []string

	// Offset is the scroll offset for long step lists.
	Offset int

	// Report is what the apply published, and what it left alone.
	Report *apply_skills.Report

	// Err is the failure of the last write.
	Err error

	// ProgressItems tracks the installation progress of each component
	// in a batch install.
	ProgressItems []BatchItem

	// Cursor is the index of the progress item under the cursor.
	Cursor int

	// ShowingLog is true when viewing the log output of the selected item.
	ShowingLog bool

	// Servers and Skills preserve the catalog context during batch install
	// so the apply step can run immediately afterwards.
	Servers []governance.MCPServer
	Skills  []governance.Skill
}

// applyingSteps lists what the setup wrote.
func applyingSteps(m Model) []string {
	steps := make([]string, 0, 2)
	if len(m.Models.Chosen) > 0 {
		steps = append(steps, "Modelos: "+joinList(modelChosen(m)))
	}
	return steps
}

// modelChosen lists the model each role uses, in the order of the roles.
func modelChosen(m Model) []string {
	out := make([]string, 0, len(m.Models.Chosen))
	for _, role := range modelRoles {
		if chosen, ok := m.Models.Chosen[role]; ok && chosen != "" {
			out = append(out, role+"="+chosen)
		}
	}
	return out
}

// applyMsg carries the result of the apply to the model.
type applyMsg struct {
	report *apply_skills.Report
	err    error
}

// batchInstallProgressMsg carries a progress update from a batch install.
type batchInstallProgressMsg struct {
	items []BatchItem
	done  bool
}

// batchInstallSequentialCmd installs items one by one, returning a command
// that processes the next item after the current one completes.
func batchInstallSequentialCmd(items []BatchItem, index int, servers []governance.MCPServer, skills []governance.Skill) tea.Cmd {
	if index >= len(items) {
		return func() tea.Msg {
			return batchInstallProgressMsg{items: items, done: true}
		}
	}
	item := items[index]
	// Skip already done/failed/skipped
	if item.Status == BatchDone || item.Status == BatchFailed || item.Status == BatchSkipped {
		return batchInstallSequentialCmd(items, index+1, servers, skills)
	}
	return func() tea.Msg {
		runner := &capturingCommandRunner{}
		svc := provisioner.NewService(runner)
		// Check if already installed or remote
		allStatuses := svc.CheckStatus(context.Background(), servers, skills)
		for _, ts := range allStatuses {
			if ts.ID == item.ID {
				if ts.Status == provisioner.StatusInstalled || ts.Status == provisioner.StatusRemote {
					items[index].Status = BatchSkipped
					nextCmd := batchInstallSequentialCmd(items, index+1, servers, skills)
					return batchInstallSequentialStepMsg{items: items, nextIndex: index + 1, nextCmd: nextCmd}
				}
			}
		}
		items[index].Status = BatchInstalling
		if err := svc.InstallTool(context.Background(), item.ID, servers, skills); err != nil {
			items[index].Status = BatchFailed
			items[index].Error = err.Error()
			items[index].Output = runner.stderr.String() + runner.stdout.String()
		} else {
			items[index].Status = BatchDone
			items[index].Output = runner.stdout.String()
		}
		nextCmd := batchInstallSequentialCmd(items, index+1, servers, skills)
		return batchInstallSequentialStepMsg{items: items, nextIndex: index + 1, nextCmd: nextCmd}
	}
}

// batchInstallSequentialStepMsg is an intermediate message that carries
// progress and chains to the next install step.
type batchInstallSequentialStepMsg struct {
	items     []BatchItem
	nextIndex int
	nextCmd   tea.Cmd
}

// applyCmd publishes the skills of the chosen roles into the chosen agents.
//
// The apply reads the machine and writes in the home of the agents, so it
// runs in a command and not in the update: a screen that blocks the
// terminal while it does it is a screen that looks frozen.
func (m Model) applyCmd() tea.Cmd {
	applier := m.Apply
	if applier == nil {
		return nil
	}
	return func() tea.Msg {
		report, err := applier.Apply(context.Background())
		return applyMsg{report: report, err: err}
	}
}

// updateApply handles the result of the apply.
//
// The screen says what was published and what was not, with the reason:
// a person who cannot see what happened in the home of their agents is a
// person who has to go and look.
func (m Model) updateApply(msg applyMsg) (tea.Model, tea.Cmd) {
	m.Applying.Report = msg.report
	if msg.err != nil {
		// A person who chose no agent chose so: there is nothing to
		// publish, and that is not a failure of the setup.
		if errors.Is(msg.err, apply_skills.ErrNoAgentChosen) {
			m.Applying.Err = nil
			m.Applying.Steps = append(m.Applying.Steps, "Skills: no se eligio ningun agente")
			return m, nil
		}
		m.Applying.Err = msg.err
		return m, nil
	}
	m.Applying.Steps = append(m.Applying.Steps, applySteps(msg.report)...)
	return m, nil
}

// applySteps lists what the apply published, per agent, and what it left
// alone.
func applySteps(report *apply_skills.Report) []string {
	steps := make([]string, 0, len(report.Published)+len(report.Skipped))
	for _, publication := range report.Published {
		steps = append(steps, fmt.Sprintf("Skills %s: %s (%s)",
			publication.Agent, publication.Skill, mechanismLabel(publication.Mechanism)))
	}
	for _, mcpPub := range report.PublishedMCP {
		steps = append(steps, fmt.Sprintf("MCP %s: %s (config)",
			mcpPub.Agent, mcpPub.Server))
	}
	for _, rolePub := range report.PublishedRoles {
		steps = append(steps, fmt.Sprintf("Rol %s: %s (harness)",
			rolePub.Agent, rolePub.Role))
	}
	for _, hook := range report.PublishedHooks {
		steps = append(steps, fmt.Sprintf("Hook: %s", hook))
	}
	for _, skipped := range report.Skipped {
		who := skipped.Skill
		if skipped.Agent != "" {
			who = string(skipped.Agent) + "/" + skipped.Skill
		}
		steps = append(steps, fmt.Sprintf("%s: no se publico (%s)", who, skipped.Reason))
	}
	return steps
}

// mechanismLabel names the mechanism in the language of the screen.
func mechanismLabel(mechanism string) string {
	switch mechanism {
	case "native":
		return "nativo"
	case "symlink":
		return "enlace"
	case "index":
		return "indice"
	}
	return mechanism
}

// isBatchInstalling reports whether batch component installation is actively in progress.
func (m Model) isBatchInstalling() bool {
	for _, item := range m.Applying.ProgressItems {
		if item.Status == BatchInstalling || item.Status == BatchPending {
			return true
		}
	}
	return false
}

// updateApplying handles the messages of the applying screen.
func (m Model) updateApplying(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Handle batch install progress messages
	if batchMsg, ok := msg.(batchInstallProgressMsg); ok {
		m.Applying.ProgressItems = batchMsg.items
		if batchMsg.done {
			// Batch install complete — add steps and run applyCmd to publish configurations and links
			for _, item := range batchMsg.items {
				switch item.Status {
				case BatchDone:
					m.Applying.Steps = append(m.Applying.Steps, "✓ "+item.ID+" ("+item.Kind+")")
				case BatchFailed:
					m.Applying.Steps = append(m.Applying.Steps, "! "+item.ID+" ("+item.Kind+"): "+item.Error)
				}
			}
			m.Applying.Cursor = 0
			return m, m.applyCmd()
		}
		return m, nil
	}
	// Handle sequential step messages
	if stepMsg, ok := msg.(batchInstallSequentialStepMsg); ok {
		m.Applying.ProgressItems = stepMsg.items
		return m, stepMsg.nextCmd
	}
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "up", "k":
		if m.Applying.ShowingLog {
			return m, nil
		}
		if len(m.Applying.ProgressItems) > 0 {
			total := len(m.Applying.ProgressItems)
			if m.Applying.Cursor > 0 {
				m.Applying.Cursor--
			} else {
				m.Applying.Cursor = total - 1
			}
		} else {
			if m.Applying.Offset > 0 {
				m.Applying.Offset--
			}
		}
		return m, nil
	case "down", "j":
		if m.Applying.ShowingLog {
			return m, nil
		}
		if len(m.Applying.ProgressItems) > 0 {
			total := len(m.Applying.ProgressItems)
			if m.Applying.Cursor < total-1 {
				m.Applying.Cursor++
			} else {
				m.Applying.Cursor = 0
			}
		} else {
			formatted := formatApplyingStepsTree(m.Applying.Steps)
			maxVisible := m.applyingVisibleRows()
			if len(formatted) > maxVisible {
				if m.Applying.Offset < len(formatted)-maxVisible {
					m.Applying.Offset++
				}
			}
		}
		return m, nil
	case "d":
		if len(m.Applying.ProgressItems) > 0 && m.Applying.Cursor < len(m.Applying.ProgressItems) {
			m.Applying.ShowingLog = !m.Applying.ShowingLog
		}
		return m, nil
	case "q":
		if m.Applying.ShowingLog {
			m.Applying.ShowingLog = false
			return m, nil
		}
		return m, nil
	case "enter":
		if m.Applying.ShowingLog {
			m.Applying.ShowingLog = false
			return m, nil
		}
		if m.isBatchInstalling() {
			return m, nil
		}
		m.Screen = ScreenComplete
		m.Previous = ScreenApplying
		return m, nil
	case "esc":
		if m.Applying.ShowingLog {
			m.Applying.ShowingLog = false
			return m, nil
		}
		if m.isBatchInstalling() {
			return m, nil
		}
		m.Screen = ScreenMenu
		m.Previous = ScreenApplying
		return m, nil
	}
	return m, nil
}

// updateComplete handles the messages of the last screen.
func (m Model) updateComplete(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "esc", "enter":
		m.Screen = ScreenMenu
		m.Previous = ScreenComplete
		return m, nil
	}
	return m, nil
}

// joinList renders a list of names as one line.
func joinList(names []string) string {
	out := ""
	for i, name := range names {
		if i > 0 {
			out += ", "
		}
		out += name
	}
	return out
}
