package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// The entries of the menu, in the order they are drawn.
const (
	menuInstall = iota
	menuSync
	menuProviders
	menuModels
	menuDelegationMode
	menuNavigation
	menuSkillsManage
	menuNativeRoleModels
	menuChat
	menuProjects
	menuKnowledge
	menuQuit
)

// Menu is the state of the menu.
//
// The menu is the home of the setup: it offers what the machine can be asked
// to do, and the person chooses. A setup that decides by itself what the
// person wanted is a setup that guesses.
type Menu struct {
	Picker Picker
}

// menuOptions are the entries of the menu.
//
// Every capability of pandorx is accessible from here: installing configurations
// to individual agents, managing models and providers, and operating through the
// conversational orchestrator chat.
func menuOptions() []string {
	return []string{
		"Instalar la configuracion",
		"Sincronizar configuraciones",
		"Proveedores y credenciales (API Keys)",
		"Configurar roles",
		"Modo de delegación",
		"Navegación de código (LSP)",
		"Gestionar skills",
		"Modelos de subagentes nativos",
		"Chat con el Orquestador (Ejecutar Flujo)",
		"Proyectos registrados (Hub)",
		"Conocimiento global",
		"Salir",
	}
}

// menuEntryIndent is the indentation of the entries under a section
// header. The headers stay flush left so the shape of the sections reads
// at a glance.
const menuEntryIndent = "  "

// menuSections associates each section header with the range of entries it
// contains. The headers are drawn, never selected: the picker only visits
// the entries, which is why this table exists only to draw the panel.
// Salir is the last entry and belongs to no section.
var menuSections = []struct {
	name  string
	first int
	last  int
}{
	{"Setup", menuInstall, menuSync},
	{"Configuración", menuProviders, menuNativeRoleModels},
	{"Espacio de trabajo", menuChat, menuKnowledge},
}

// viewMenuEntries renders the entries of the menu grouped under their
// section headers with active-row highlight and a subtle divider before Salir.
func viewMenuEntries(p Picker, width int) string {
	iw := innerWidth(width)
	rowWidth := iw - len(menuEntryIndent)
	if rowWidth < 12 {
		rowWidth = 12
	}

	lines := make([]string, 0, len(p.Options)+len(menuSections)+2)
	renderEntry := func(idx int) {
		if idx < 0 || idx >= len(p.Options) {
			return
		}
		if idx == p.Cursor {
			lines = append(lines, menuEntryIndent+selectedRowStyle.Width(rowWidth).Render("> "+p.Options[idx]))
		} else {
			lines = append(lines, menuEntryIndent+bodyStyle.Width(rowWidth).Render("  "+p.Options[idx]))
		}
	}

	for _, section := range menuSections {
		lines = append(lines, subtitle(section.name))
		for i := section.first; i <= section.last; i++ {
			renderEntry(i)
		}
	}
	// Subtle divider before Salir so the exit action is visually separated.
	lines = append(lines, renderDivider(iw))
	renderEntry(menuQuit)
	return join(lines...)
}

// updateMenu handles the messages of the menu.
func (m Model) updateMenu(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch key.String() {
	case "up", "k":
		m.Menu.Picker.Move(-1)
	case "down", "j":
		m.Menu.Picker.Move(1)
	case "q":
		// The menu is the only screen that promises to quit with a
		// letter: the other ones have a field, and a field that loses a
		// character is a field that corrupts what is typed in it.
		m.Quitting = true
		return m, tea.Quit
	case "enter":
		switch m.Menu.Picker.Cursor {
		case menuInstall:
			m.capabilityPreset = ""
			// The installation starts by looking at the agents: the
			// configuration we install goes into the home of the agents
			// the machine has.
			m.pushScreen(ScreenDetection)
			m.Detection = Detection{Loading: true, Installing: true}
			return m, m.detectCmd()
		case menuSync:
			// Synchronization does not need a new detection: the manifest
			// already says which agents pandorx installed. Run the sync
			// directly and show the report.
			m.pushScreen(ScreenSyncing)
			return m, m.syncCmd()
		case menuProjects:
			m.pushScreen(ScreenProjectsHub)
			m.Projects = ProjectsHub{Loading: true}
			return m, m.projectsCmd()
		case menuKnowledge:
			m.pushScreen(ScreenKnowledgeHub)
			m.Knowledge = KnowledgeHub{Loading: true}
			return m, m.knowledgeCmd()
		case menuModels:
			// Configure the roles of the machine: the models are read
			// from and written to the configuration of the machine.
			m.pushScreen(ScreenModels)
			return m, m.modelsCmd()
		case menuProviders:
			m.pushScreen(ScreenProviders)
			return m, nil
		case menuDelegationMode:
			m.DelegationMode = newDelegationMode()
			m.pushScreen(ScreenDelegationMode)
			return m, m.delegationModeCmd()
		case menuNavigation:
			m.Navigation = NavigationScreen{busy: true}
			m.pushScreen(ScreenNavigation)
			return m, m.loadNavigationCmd(-1, "", false)
		case menuSkillsManage:
			m.pushScreen(ScreenSkillsManage)
			m.SkillsManage = newSkillsManage()
			return m, nil
		case menuNativeRoleModels:
			m.NativeRoleModels = newNativeRoleModelsScreen()
			m.pushScreen(ScreenNativeRoleModels)
			return m, m.loadNativeRoleModelsCmd()
		case menuChat:
			m.pushScreen(ScreenChat)
			// The conversation of the workspace is read when the chat
			// opens: a chat that was closed and reopened shows the thread
			// it left.
			return m, tea.Batch(m.Chat.Input.Focus(), m.loadConversationCmd())
		default:
			m.Quitting = true
			return m, tea.Quit
		}
	}
	return m, nil
}

// viewMenu renders the menu.
func (m Model) viewMenu() string {
	lines := make([]string, 0, 10)

	// The banner is the title of the menu, and it auto-collapses on short or
	// narrow terminals to keep the menu scannable without scrolling.
	if bannerVisibleForSize(m.Width, m.Height) {
		lines = append(lines, renderBanner(), "")
	} else {
		lines = append(lines, title("pandorx"), "")
	}

	lines = append(lines,
		hintStyle.Width(effectiveWidth(m.Width)-2).Render("Configuración de esta máquina: credenciales, roles y modo de delegación."),
		"",
	)

	// 1. Machine state panel
	if m.StateErr != nil {
		lines = append(lines, renderCallout("error", "no se pudo leer el estado: "+m.StateErr.Error(), m.Width), "")
	} else {
		stateText := m.viewState()
		if stateText != "" {
			lines = append(lines, stateText, "")
		}
	}

	// 2. Menu options panel
	menuPanel := panelStyle.Width(panelWidth(m.Width)).Render(viewMenuEntries(m.Menu.Picker, m.Width))
	lines = append(lines, menuPanel, "")

	// 3. Footer with styled keycaps
	footer := renderFooter([]keyBind{
		{Key: "↑/↓", Label: "navegar"},
		{Key: "Enter", Label: "continuar"},
		{Key: "Q", Label: "salir"},
	}, m.Width)
	lines = append(lines, footer)

	return join(lines...)
}
