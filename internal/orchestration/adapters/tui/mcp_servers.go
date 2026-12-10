package tui

import (
	"bytes"
	"context"
	"fmt"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	mcphealth "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/mcp"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/provisioner"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// MCPServers is the state of the setup screen for MCP servers in the user's catalog.
//
// The screen writes nothing: the choice travels with the model, and setup
// applies it to the selected agents.
type MCPServers struct {
	manageOnly bool
	// Servers are the servers the catalog holds, in the order they are
	// shown.
	Servers []governance.MCPServer

	// Checklist is the list the person chooses from.
	Checklist Checklist

	// Loaded is true when the catalog answered: before it answers there is
	// nothing to choose.
	Loaded bool

	// Continuing is true when the person asked to continue before the
	// answer arrived: the screen continues as soon as the answer is there.
	Continuing bool

	// Err is the failure of the last read.
	Err error

	// InstallStatus holds the installation status of each MCP server, keyed
	// by server id. It is filled when the catalog answers and is refreshed
	// after an installation.
	InstallStatus map[string]provisioner.ToolStatus

	// InstallingID is the id of the server currently being installed. While
	// it matches a server id, that row shows a spinner instead of its badge.
	InstallingID string

	// StatusMsg is a temporary message shown after an install attempt
	// (success or failure). It clears itself after a few seconds.
	StatusMsg string

	// BatchInstalling is true while batch install is in progress.
	BatchInstalling bool

	// BatchProgress tracks the progress of each server in a batch install.
	BatchProgress []BatchItem

	probe            *mcpProbeRequest
	health           map[string]provisioner.HealthReport
	showProbeDetails bool
}

// mcpServersMsg carries the servers to the screen.
type mcpServersMsg struct {
	servers []governance.MCPServer
	err     error
}

// mcpServersCmd retires shipped servers and reads the user's MCP catalog.
func (m Model) mcpServersCmd() tea.Cmd {
	caps := m.Capabilities
	return func() tea.Msg {
		if caps == nil {
			return mcpServersMsg{err: fmt.Errorf("no catalog of capabilities is available")}
		}
		if err := caps.SeedMCPServers(context.Background()); err != nil {
			return mcpServersMsg{err: err}
		}
		servers, err := caps.ListMCPServers(context.Background())
		if err == nil {
			servers = mergeRecommendedMCPServers(servers)
		}
		return mcpServersMsg{servers: servers, err: err}
	}
}

func mergeRecommendedMCPServers(existing []governance.MCPServer) []governance.MCPServer {
	if len(existing) > 0 {
		return existing
	}
	recs := governance.RecommendedMCPServers()
	for i := range recs {
		recs[i].Recommended = false
	}
	return recs
}

// mcpServersLoaded receives the answer of the catalog.
//
// The answer belongs to this screen and not to the one the person may be on:
// a list that arrives after she left the screen is not handled by another
// screen. The choice she made survives an answer that comes twice.
func (m Model) mcpServersLoaded(msg mcpServersMsg) (tea.Model, tea.Cmd) {
	firstLoad := !m.MCPServers.Loaded || m.MCPServers.Err != nil
	m.MCPServers.Servers = msg.servers
	m.MCPServers.Err = msg.err
	m.MCPServers.Loaded = true
	m.MCPServers.Checklist = mcpChecklist(msg.servers, m.MCPServers.Checklist.Selected)
	if firstLoad && m.capabilityPreset != "" && !m.MCPServers.manageOnly {
		selectPresetIDs(&m.MCPServers.Checklist, m.capabilityPreset.Resolve(msg.servers, nil).MCPServers)
	}
	if msg.err != nil {
		// The list did not arrive: the failure is shown, and the screen
		// does not continue past it.
		m.MCPServers.Continuing = false
		return m, nil
	}
	// Check the installation status of every server so the screen can show
	// badges next to each one.
	m.MCPServers.InstallStatus = mcpInstallStatuses(msg.servers)
	if !m.MCPServers.Continuing {
		return m, nil
	}
	// The person asked to continue while the list was coming: the screen
	// continues now that the list is here.
	m.MCPServers.Continuing = false
	m.pushScreen(ScreenSkills)
	return m, m.skillsCmd()
}

// updateMCPServers handles the keys of the screen of the MCP servers.
func (m Model) updateMCPServers(msg tea.Msg) (tea.Model, tea.Cmd) {
	// Handle batch progress messages
	if batchMsg, ok := msg.(mcpBatchProgressMsg); ok {
		m.MCPServers.BatchProgress = batchMsg.items
		if batchMsg.done {
			m.MCPServers.BatchInstalling = false
			// Navigate to skills screen after batch completes
			m.pushScreen(ScreenSkills)
			return m, m.skillsCmd()
		}
		return m, batchMsg.next
	}
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if !m.MCPServers.manageOnly && m.chooseCapabilityPreset(msg.String()) {
			return m, nil
		}
		if m.MCPServers.manageOnly {
			switch msg.String() {
			case " ", "space", "ctrl+a", "ctrl+d":
				return m, nil
			case "enter":
				m.cancelMCPProbe()
				m.Skills = Skills{manageOnly: true}
				m.pushScreen(ScreenSkills)
				return m, m.skillsCmd()
			}
		}
		switch msg.String() {
		case "esc":
			if m.MCPServers.showProbeDetails {
				m.MCPServers.showProbeDetails = false
				return m, nil
			}
			if m.MCPServers.BatchInstalling {
				return m, nil
			}
			m.cancelMCPProbe()
			m.popScreen()
			m.MCPServers = MCPServers{}
			return m, nil
		case "up", "k":
			m.MCPServers.showProbeDetails = false
			m.MCPServers.Checklist.moveCursor(-1)
			return m, nil
		case "down", "j":
			m.MCPServers.showProbeDetails = false
			m.MCPServers.Checklist.moveCursor(1)
			return m, nil
		case " ", "space":
			m.MCPServers.Checklist.toggle()
			return m, nil
		case "ctrl+a":
			// Select all servers
			for _, id := range m.MCPServers.Checklist.IDs {
				m.MCPServers.Checklist.Selected[id] = true
			}
			return m, nil
		case "ctrl+d":
			// Deselect all servers
			for _, id := range m.MCPServers.Checklist.IDs {
				m.MCPServers.Checklist.Selected[id] = false
			}
			return m, nil
		case "t":
			return m.startMCPProbe()
		case "d":
			if report, ok := m.selectedMCPHealth(); ok && report.Status != provisioner.HealthHealthy {
				m.MCPServers.showProbeDetails = !m.MCPServers.showProbeDetails
			}
			return m, nil
		case "enter":
			if m.MCPServers.Err != nil {
				// The list did not arrive: the failure is shown, and the
				// screen waits for the person to go back.
				return m, nil
			}
			if !m.MCPServers.Loaded {
				// The list is still coming: the screen continues when it
				// arrives, and not before.
				m.MCPServers.Continuing = true
				return m, nil
			}
			// The servers are chosen: the next step offers the skills.
			// The choice travels with the model, and the installer is
			// the one that writes it in the home of the agents.
			m.cancelMCPProbe()
			m.pushScreen(ScreenSkills)
			return m, m.skillsCmd()
		}
	}
	return m, nil
}

type mcpProbeRequest struct {
	id     string
	cancel context.CancelFunc
}

type mcpProbeMsg struct {
	request *mcpProbeRequest
	report  provisioner.HealthReport
}

func (m Model) startMCPProbe() (tea.Model, tea.Cmd) {
	cursor := m.MCPServers.Checklist.Cursor
	if cursor < 0 || cursor >= len(m.MCPServers.Servers) || m.MCPServers.BatchInstalling {
		return m, nil
	}
	server := m.MCPServers.Servers[cursor]
	m.cancelMCPProbe()
	ctx, cancel := context.WithCancel(context.Background())
	request := &mcpProbeRequest{id: server.ID, cancel: cancel}
	m.MCPServers.probe = request
	m.MCPServers.showProbeDetails = false
	return m, func() tea.Msg {
		workspace, err := orchdelegation.ResolveWorkspace("", os.Getenv(orchdelegation.WorkspaceEnvVar))
		if err != nil {
			return mcpProbeMsg{request, provisioner.HealthReport{Status: provisioner.HealthUnhealthy, Error: err.Error()}}
		}
		return mcpProbeMsg{request, provisioner.ProbeHealth(ctx, mcphealth.HealthProbeMCP{}, server, workspace.Dir)}
	}
}

func (m *Model) cancelMCPProbe() {
	if request := m.MCPServers.probe; request != nil {
		request.cancel()
		m.MCPServers.probe = nil
	}
}

func (m Model) updateMCPProbe(msg mcpProbeMsg) (tea.Model, tea.Cmd) {
	if m.MCPServers.probe == nil || m.MCPServers.probe != msg.request {
		return m, nil
	}
	m.cancelMCPProbe()
	if m.MCPServers.health == nil {
		m.MCPServers.health = make(map[string]provisioner.HealthReport)
	}
	m.MCPServers.health[msg.request.id] = msg.report
	return m, nil
}

func (m Model) selectedMCPHealth() (provisioner.HealthReport, bool) {
	cursor := m.MCPServers.Checklist.Cursor
	if cursor >= 0 && cursor < len(m.MCPServers.Servers) {
		report, ok := m.MCPServers.health[m.MCPServers.Servers[cursor].ID]
		return report, ok
	}
	return provisioner.HealthReport{}, false
}

// mcpBatchProgressMsg carries progress updates for MCP batch install.
type mcpBatchProgressMsg struct {
	items []BatchItem
	done  bool
	next  tea.Cmd
}

// installAllSelectedMCPCmd returns a command that installs all selected
// servers that are not yet installed and not remote.
// It only triggers when InstallStatus is populated (non-nil) so that
// tests and flows that skip status checks still navigate normally.
func (m Model) installAllSelectedMCPCmd() tea.Cmd {
	if m.MCPServers.InstallStatus == nil {
		return nil
	}
	var items []BatchItem
	for _, server := range m.MCPServers.Servers {
		if !m.MCPServers.Checklist.Selected[server.ID] {
			continue
		}
		st, ok := m.MCPServers.InstallStatus[server.ID]
		if ok && (st.Status == provisioner.StatusInstalled || st.Status == provisioner.StatusRemote) {
			continue
		}
		items = append(items, BatchItem{
			ID:     server.ID,
			Kind:   "mcp_server",
			Status: BatchPending,
		})
	}
	if len(items) == 0 {
		return nil
	}
	m.MCPServers.BatchProgress = items
	return m.mcpBatchInstallStepCmd(0)
}

// mcpBatchInstallStepCmd installs one server at a time, chaining to the next.
func (m Model) mcpBatchInstallStepCmd(index int) tea.Cmd {
	if index >= len(m.MCPServers.BatchProgress) {
		return func() tea.Msg {
			return mcpBatchProgressMsg{items: m.MCPServers.BatchProgress, done: true}
		}
	}
	item := m.MCPServers.BatchProgress[index]
	if item.Status == BatchDone || item.Status == BatchFailed {
		return m.mcpBatchInstallStepCmd(index + 1)
	}
	return func() tea.Msg {
		runner := &capturingCommandRunner{}
		svc := provisioner.NewService(runner)
		// Check current status
		statuses := svc.CheckStatus(context.Background(), m.MCPServers.Servers, nil)
		for _, ts := range statuses {
			if ts.ID == item.ID {
				if ts.Status == provisioner.StatusInstalled || ts.Status == provisioner.StatusRemote {
					m.MCPServers.BatchProgress[index].Status = BatchDone
					next := m.mcpBatchInstallStepCmd(index + 1)
					return mcpBatchProgressMsg{items: m.MCPServers.BatchProgress, done: false, next: next}
				}
			}
		}
		m.MCPServers.BatchProgress[index].Status = BatchInstalling
		if err := svc.InstallTool(context.Background(), item.ID, m.MCPServers.Servers, nil); err != nil {
			m.MCPServers.BatchProgress[index].Status = BatchFailed
			m.MCPServers.BatchProgress[index].Error = err.Error()
			m.MCPServers.BatchProgress[index].Output = runner.stderr.String() + runner.stdout.String()
		} else {
			m.MCPServers.BatchProgress[index].Status = BatchDone
			m.MCPServers.BatchProgress[index].Output = runner.stdout.String()
		}
		next := m.mcpBatchInstallStepCmd(index + 1)
		return mcpBatchProgressMsg{items: m.MCPServers.BatchProgress, done: false, next: next}
	}
}

// installMCPCmd installs the MCP server under the cursor if it is missing.
func (m Model) installMCPCmd() tea.Cmd {
	if m.MCPServers.Checklist.Cursor < 0 || m.MCPServers.Checklist.Cursor >= len(m.MCPServers.Servers) {
		return nil
	}
	server := m.MCPServers.Servers[m.MCPServers.Checklist.Cursor]
	if st, ok := m.MCPServers.InstallStatus[server.ID]; ok && st.Status == provisioner.StatusInstalled {
		return nil
	}
	if st, ok := m.MCPServers.InstallStatus[server.ID]; ok && st.Status == provisioner.StatusRemote {
		return nil
	}
	return func() tea.Msg {
		_ = server.ID
		runner := &capturingCommandRunner{}
		svc := provisioner.NewService(runner)
		if err := svc.InstallTool(context.Background(), server.ID, m.MCPServers.Servers, nil); err != nil {
			return installMsg{id: server.ID, kind: "mcp_server", err: err}
		}
		// Refresh status after installation.
		statuses := svc.CheckStatus(context.Background(), m.MCPServers.Servers, nil)
		return installMsg{id: server.ID, kind: "mcp_server", statuses: statuses}
	}
}

// installMsg carries the result of an installation attempt.
type installMsg struct {
	id       string
	kind     string // "mcp_server" or "skill"
	err      error
	statuses []provisioner.ToolStatus
}

func (m Model) updateInstallMsg(msg installMsg) (tea.Model, tea.Cmd) {
	// Clear the installing spinner.
	if msg.kind == "skill" {
		m.Skills.InstallingID = ""
	} else {
		m.MCPServers.InstallingID = ""
	}
	if msg.err != nil {
		if msg.kind == "skill" {
			m.Skills.StatusMsg = "Error instalando " + msg.id + ": " + msg.err.Error()
		} else {
			m.MCPServers.StatusMsg = "Error instalando " + msg.id + ": " + msg.err.Error()
		}
		return m, statusMsgTimeoutCmd(5 * time.Second)
	}
	if msg.statuses != nil {
		if msg.kind == "skill" {
			m.Skills.InstallStatus = make(map[string]provisioner.ToolStatus)
			for _, st := range msg.statuses {
				m.Skills.InstallStatus[st.ID] = st
			}
			m.Skills.StatusMsg = "Instalado: " + msg.id
		} else {
			m.MCPServers.InstallStatus = make(map[string]provisioner.ToolStatus)
			for _, st := range msg.statuses {
				m.MCPServers.InstallStatus[st.ID] = st
			}
			m.MCPServers.StatusMsg = "Instalado: " + msg.id
		}
		return m, statusMsgTimeoutCmd(3 * time.Second)
	}
	return m, nil
}

// viewMCPServers renders the screen of the MCP servers.
func (m Model) viewMCPServers() string {
	if m.MCPServers.Err != nil {
		return join(
			title("pandorx - servidores mcp"),
			"",
			errorText(m.MCPServers.Err.Error()),
			"",
			fmt.Sprintf("%s %s", keyCapStyle.Render("[Esc]"), hintStyle.Render("volver")),
		)
	}
	if !m.MCPServers.Loaded {
		return join(
			title("pandorx - servidores mcp"),
			"",
			body("Cargando los servidores MCP..."),
			"",
			fmt.Sprintf("%s %s", keyCapStyle.Render("[Esc]"), hintStyle.Render("volver")),
		)
	}

	// Show progress tree when batch installing
	if m.MCPServers.BatchInstalling {
		return m.viewMCPBatchProgress()
	}

	if m.MCPServers.StatusMsg != "" {
		return join(
			title("pandorx - servidores mcp"),
			"",
			body(m.MCPServers.StatusMsg),
			"",
			fmt.Sprintf("%s %s", keyCapStyle.Render("[Esc]"), hintStyle.Render("volver")),
		)
	}

	w := viewWidth - 4
	if w < 36 {
		w = 36
	}

	lines := []string{
		title("pandorx - servidores mcp"),
		"",
		body("Servidores MCP de tu catálogo para publicar en los agentes:"),
		"",
	}
	recommended := recommendedMCPServers(m.MCPServers.Servers)
	var serverLines []string
	for i, server := range m.MCPServers.Servers {
		mark := "  "
		if i == m.MCPServers.Checklist.Cursor {
			mark = "> "
		}
		badge := installBadge(m.MCPServers.InstallStatus[server.ID], m.MCPServers.InstallingID == server.ID)
		depBadge := dependencyBadge(m.MCPServers.InstallStatus[server.ID].Dependencies)
		health := ""
		if request := m.MCPServers.probe; request != nil && request.id == server.ID {
			health = " [probando sesión…]"
		} else if report, ok := m.MCPServers.health[server.ID]; ok {
			switch report.Status {
			case provisioner.HealthHealthy:
				health = fmt.Sprintf(" [activo · %d herramientas · %d ms]", report.Tools, report.Duration.Milliseconds())
			case provisioner.HealthBinaryMissing:
				health = " [binario ausente]"
			default:
				health = fmt.Sprintf(" [falló la sonda · %d ms]", report.Duration.Milliseconds())
			}
		}
		serverLines = append(serverLines, mark+capabilityLine(server.ID,
			recommended[server.ID], m.MCPServers.Checklist.Selected[server.ID])+" "+badge+depBadge+health)
		if server.Description != "" {
			serverLines = append(serverLines, subtleStyle.Render("      "+server.Description))
		}
	}

	if len(serverLines) == 0 {
		serverLines = []string{
			body("  No hay servidores MCP registrados en tu catálogo local."),
			"",
			subtleStyle.Render("  Recomendados (instalación oficial con npx):"),
			subtleStyle.Render("    • dbhub      npx -y @bytebase/dbhub@latest --transport stdio"),
			subtleStyle.Render("    • codegraph  npx @colbymchenry/codegraph"),
			subtleStyle.Render("    • context7   npx ctx7@latest setup"),
			"",
			subtleStyle.Render("  Pulsa [Enter] para continuar sin MCP externos o [Esc] para volver."),
		}
	}

	serversPanel := panelStyle.Width(w).Render(join(serverLines...))
	lines = append(lines, serversPanel, "")
	if report, ok := m.selectedMCPHealth(); ok && m.MCPServers.showProbeDetails {
		lines = append(lines, body(report.Error))
		if report.Stderr != "" {
			lines = append(lines, body(report.Stderr))
		}
		lines = append(lines, "")
	}
	lines = append(lines, keyCapStyle.Render("[t]")+" probar   "+keyCapStyle.Render("[d]")+" ver diagnóstico")

	footer := fmt.Sprintf("%s %s   %s %s   %s %s   %s %s   %s %s",
		keyCapStyle.Render("[Space]"), hintStyle.Render("elegir"),
		keyCapStyle.Render("[Ctrl+a]"), hintStyle.Render("todos"),
		keyCapStyle.Render("[Ctrl+d]"), hintStyle.Render("ninguno"),
		keyCapStyle.Render("[Enter]"), hintStyle.Render("continuar"),
		keyCapStyle.Render("[Esc]"), hintStyle.Render("volver"),
	)
	if m.MCPServers.manageOnly {
		footer = keyFooter("[Enter]", "ver skills", "[Esc]", "volver")
	} else {
		lines = append(lines, hintStyle.Render(capabilityPresetHelp))
		if m.capabilityPreset != "" {
			lines = append(lines, hintStyle.Render("Preset elegido: "+string(m.capabilityPreset)))
		}
	}
	lines = append(lines, footer)
	return join(lines...)
}

// viewMCPBatchProgress renders the progress tree during batch installation.
func (m Model) viewMCPBatchProgress() string {
	w := viewWidth - 4
	if w < 36 {
		w = 36
	}

	doneCount := 0
	failedCount := 0
	installingCount := 0
	for _, item := range m.MCPServers.BatchProgress {
		switch item.Status {
		case BatchDone:
			doneCount++
		case BatchFailed:
			failedCount++
		case BatchInstalling:
			installingCount++
		}
	}
	total := len(m.MCPServers.BatchProgress)
	completed := doneCount + failedCount

	lines := []string{
		title("pandorx - instalando servidores mcp"),
		"",
		bold(fmt.Sprintf("Instalación por lotes: %d/%d completados (%d ✓, %d !)",
			completed, total, doneCount, failedCount)),
		"",
	}

	var progressLines []string
	for _, item := range m.MCPServers.BatchProgress {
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

// installBadge returns a short status badge for a tool's installation status.
// installing shows a spinner instead of the badge while the command runs.
func installBadge(st provisioner.ToolStatus, installing bool) string {
	if installing {
		return hintStyle.Render("[⟳ Instalando...]")
	}
	switch st.Status {
	case provisioner.StatusInstalled:
		return hintStyle.Render("[✓ Instalado]")
	case provisioner.StatusRemote:
		return hintStyle.Render("[remoto]")
	default:
		return hintStyle.Render("[! No instalado]")
	}
}

// dependencyBadge returns a short badge showing the required dependencies
// for installation (e.g. "[npm]", "[go]"). Empty when no dependencies.
func dependencyBadge(deps []string) string {
	if len(deps) == 0 {
		return ""
	}
	return hintStyle.Render(" [" + deps[0] + "]")
}

// recommendedMCPServers says which servers start chosen: the ones the catalog
// marks as recommended. Pandorx ships no MCP servers, so the catalog —the
// person's curation— is the only source.
func recommendedMCPServers(servers []governance.MCPServer) map[string]bool {
	recommended := make(map[string]bool, len(servers))
	for _, server := range servers {
		recommended[server.ID] = server.Recommended
	}
	return recommended
}

// mcpChecklist builds the checklist of the servers: the ones pandorx
// recommends start chosen.
//
// The choice of the person survives a list that arrives again: a server she
// deselected stays deselected.
func mcpChecklist(servers []governance.MCPServer, chosen map[string]bool) Checklist {
	ids := make([]string, 0, len(servers))
	recommended := recommendedMCPServers(servers)
	for _, server := range servers {
		ids = append(ids, server.ID)
	}
	list := newChecklist(ids, recommended)
	for id, was := range chosen {
		if _, there := list.Selected[id]; there {
			list.Selected[id] = was
		}
	}
	return list
}

// SelectedMCPServers returns the identifiers of the MCP servers the person
// chose.
//
// The choice travels with the model: the installer reads it when it writes
// the home of the agents.
func (m Model) SelectedMCPServers() []string {
	return m.MCPServers.Checklist.chosen()
}

// capturingCommandRunner runs commands on the host OS from the TUI and
// captures their output so it does not leak into the TUI render and scramble
// the screen while a package manager is printing progress.
type capturingCommandRunner struct {
	stdout bytes.Buffer
	stderr bytes.Buffer
}

func (r *capturingCommandRunner) Run(ctx context.Context, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &r.stdout
	cmd.Stderr = &r.stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, r.stderr.String())
	}
	return nil
}
