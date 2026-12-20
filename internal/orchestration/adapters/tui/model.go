// Package tui is the interactive terminal interface of pandorx.
//
// The setup fills the configuration of the machine: the credentials, the
// models, the roles and the authorization to delegate. It is a machine of
// states with its own router, not a sequence of questions: a person who
// changes their mind has to be able to go back.
//
// The screens are files of this package, one per step, and the model holds
// the state of every one of them. What a screen does is a decision of the
// setup, not of the terminal: the terminal is only the surface.
package tui

import (
	"context"
	"fmt"
	"time"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// Screen is one step of the setup.
type Screen int

// statusMsgTimeoutMsg clears a temporary status message after a few seconds.
type statusMsgTimeoutMsg struct{}

// statusMsgTimeoutCmd returns a command that clears the status message after
// the given duration.
func statusMsgTimeoutCmd(duration time.Duration) tea.Cmd {
	return tea.Tick(duration, func(_ time.Time) tea.Msg {
		return statusMsgTimeoutMsg{}
	})
}

const (
	// ScreenMenu is the home of the setup: it offers what the machine can
	// be asked to do.
	ScreenMenu Screen = iota
	// ScreenDetection reports the agents the machine has.
	ScreenDetection
	// ScreenConfigurations shows the roles that are going to be installed
	// and how much each one explains.
	ScreenConfigurations
	// ScreenMCPServers offers the MCP servers the machine can have.
	ScreenMCPServers
	// ScreenSkills offers the skills the machine can have.
	ScreenSkills
	// ScreenSkillsManage allows managing per-agent skill assignments.
	ScreenSkillsManage
	// ScreenSkillsDetect scans for loose skills and centralizes the chosen ones.
	ScreenSkillsDetect
	// ScreenSkillsAgents assigns skills to one agent at a time.
	ScreenSkillsAgents
	// ScreenModels picks the model each role uses.
	ScreenModels
	// ScreenDelegationMode configures the delegation mode and authorization.
	ScreenDelegationMode
	// ScreenNativeAgents assigns host-native subagents to the Pandorx roles.
	ScreenNativeAgents
	// ScreenNativeRoleModels configures per-(provider, role) native subagent models.
	ScreenNativeRoleModels
	// ScreenNavigation configures workspace LSP settings.
	ScreenNavigation
	// ScreenApplying writes what the setup decided.
	ScreenApplying
	// ScreenSyncing refreshes the configurations of already-installed agents.
	ScreenSyncing
	// ScreenComplete says what to run next.
	ScreenComplete
	// ScreenProviders configures API keys and credentials for providers.
	ScreenProviders
	// ScreenChat is the conversational flow runner with the orchestrator.
	ScreenChat
	// ScreenMCPAgents edits the MCP assignment of a selected agent.
	ScreenMCPAgents
	// ScreenProjectsHub lists registered project workspaces and their stored configuration.
	ScreenProjectsHub
	// ScreenKnowledgeHub lists entries stored in the global knowledge database.
	ScreenKnowledgeHub
)

// String names the screen, for the title of the step.
func (s Screen) String() string {
	switch s {
	case ScreenMenu:
		return "pandorx"
	case ScreenDetection:
		return "Agentes"
	case ScreenConfigurations:
		return "Configuraciones"
	case ScreenMCPServers:
		return "Servidores MCP"
	case ScreenSkills:
		return "Skills"
	case ScreenSkillsManage:
		return "Gestionar skills y MCP"
	case ScreenSkillsDetect:
		return "Detectar skills sueltas"
	case ScreenSkillsAgents:
		return "Skills por agente"
	case ScreenMCPAgents:
		return "MCP por agente"
	case ScreenModels:
		return "Modelos"
	case ScreenDelegationMode:
		return "Modo de delegación"
	case ScreenNativeAgents:
		return "Agentes nativos"
	case ScreenNativeRoleModels:
		return "Modelos de subagentes nativos"
	case ScreenNavigation:
		return "Navegación de código"
	case ScreenApplying:
		return "Aplicando"
	case ScreenSyncing:
		return "Sincronizando"
	case ScreenComplete:
		return "Listo"
	case ScreenProviders:
		return "Proveedores y Credenciales"
	case ScreenChat:
		return "Chat"
	case ScreenProjectsHub:
		return "Proyectos registrados (Hub)"
	case ScreenKnowledgeHub:
		return "Conocimiento global"
	}
	return "?"
}

// Detector reports which agents the machine has.
//
// It is a port and not the service itself: the screen only shows what the
// detection found, and a test can show what it wants.
type Detector interface {
	Detect(ctx context.Context, ids []agents.AgentID) ([]agents.Detection, error)
}

// Configurator is the configuration the setup writes.
//
// The credentials it stores are the ones of the machine: the key that pays
// for the tokens is the same in every project.
type Configurator interface {
	// SetAPIKey stores the credential of a provider.
	SetAPIKey(ctx context.Context, provider, key string) error
	// DeleteAPIKey removes the credential of a provider.
	DeleteAPIKey(ctx context.Context, provider string) error
	// GetAPIKey reads the credential of a provider.
	GetAPIKey(ctx context.Context, provider string) (string, error)
	// GetRoleAssignments reads the model each role uses.
	GetRoleAssignments(ctx context.Context) (governance.RoleAssignments, error)
	// GetConfiguredRoleAssignments reads the model each role uses, without
	// the defaults of the roles nobody configured.
	GetConfiguredRoleAssignments(ctx context.Context) (governance.RoleAssignments, error)
	// SetRoleAssignments writes the model each role uses.
	SetRoleAssignments(ctx context.Context, assignments governance.RoleAssignments) error
	// GetCombinedCatalog lists the models the machine knows.
	GetCombinedCatalog(ctx context.Context) ([]governance.ModelCatalogEntry, error)
	// GetAvailableModels lists the models the machine can use: the ones
	// whose provider has a credential.
	GetAvailableModels(ctx context.Context) ([]governance.ModelCatalogEntry, error)
	// AddCustomModel registers a model the machine does not know, so the id
	// the person chose is the id that runs.
	AddCustomModel(ctx context.Context, entry governance.ModelCatalogEntry) error
	// GetProviderMode returns the saved transport mode of a provider, or ""
	// when none has been decided.
	GetProviderMode(ctx context.Context, provider string) (string, error)
	// SetProviderMode stores the transport mode of a provider and persists it.
	// mode must be "cli", "api", or "" to clear.
	SetProviderMode(ctx context.Context, provider, mode string) error
	// GetMultiProviderDelegation reads whether delegation uses external providers.
	GetMultiProviderDelegation(ctx context.Context) (bool, error)
	// SetMultiProviderDelegation stores whether delegation uses external providers.
	SetMultiProviderDelegation(ctx context.Context, enabled bool) error
}

// ModelLister asks a provider which models it offers.
//
// It is a port and not the service itself: the screen asks who knows and
// decides what to do with the answer.
type ModelLister interface {
	// List returns the models the agent offers and the source that
	// answered. An error means the source did not answer.
	List(ctx context.Context, agent string, credential string) ([]governance.ModelOffer, governance.ModelSource, error)
}

// RequirementRequest is an explicit formal-flow command or plan decision.
type RequirementRequest struct {
	Task      string
	LineageID string
	// ChatSessionID is the conversation the flow belongs to. The chat fills
	// it from its active scope so the lineage is bound to the same
	// conversation that opened the plan (ADR 0041 D1/D2).
	ChatSessionID string
	// UserMessage is what the person wrote to start or decide the flow. It
	// is persisted as their turn of the conversation, so the thread keeps
	// the question next to the answer.
	UserMessage  string
	PlanDecision string
	PlanRevision int
	PlanFeedback string
}

// RequirementResult reports either a persisted plan checkpoint or a completed flow.
type RequirementResult struct {
	LineageID            string
	State                string
	Plan                 string
	PlanRevision         int
	AwaitingPlanApproval bool
	// PlanReview holds the early review findings when review_plan is enabled.
	PlanReview *orchdomain.PlanReviewResult
	Summary    string
}

// RequirementRunner executes the governed flow used by the formal REQ path.
type RequirementRunner interface {
	RunRequirement(context.Context, RequirementRequest) (RequirementResult, error)
	// PendingCheckpoint inspects the workspace store for an unapproved plan
	// checkpoint bound to the given conversation or task.
	PendingCheckpoint(context.Context, PendingScope) (*PendingPlan, error)
}

// Roles is the catalog of the roles.
type Roles interface {
	// List returns the roles the catalog holds.
	List(ctx context.Context) ([]governance.AgentProfile, error)
	// Seed installs the roles pandorx ships, and returns the ones it
	// installed.
	Seed(ctx context.Context) ([]string, error)
	// UpdateRole writes a role of the catalog.
	UpdateRole(ctx context.Context, profile governance.AgentProfile) error
}

// Capabilities is what the setup needs to offer the MCP servers and the
// skills the machine can have.
//
// It is a port of its own and not part of Roles: the roles are the
// configuration of the agents, and these are the tools the agents get.
type Capabilities interface {
	// ListMCPServers returns the MCP servers the catalog holds.
	ListMCPServers(ctx context.Context) ([]governance.MCPServer, error)
	// SeedMCPServers installs the MCP servers pandorx ships.
	SeedMCPServers(ctx context.Context) error
	// ListSkills returns the skills the catalog holds.
	ListSkills(ctx context.Context) ([]governance.Skill, error)
	// SeedSkills installs the skills pandorx ships.
	SeedSkills(ctx context.Context) error
}

// Manifest is where the setup records the choice of the person: the agents
// the configuration goes into and the skills that go with them.
//
// The choice has to survive the closing of the setup: an installer that asks
// and forgets is an installer that asks for nothing.
type Manifest interface {
	// SaveTargets records the choice of the person.
	SaveTargets(ctx context.Context, targets agents.ManifestTargets) error
}

// TargetsLoader is an optional capability of a Manifest: reading back the
// choice of the person, so a screen can start from what is recorded.
type TargetsLoader interface {
	LoadTargets(ctx context.Context) (agents.ManifestTargets, error)
}

// Harvester centralizes the loose skills found in the home of the agents.
type Harvester interface {
	Harvest(ctx context.Context, req apply_skills.HarvestRequest) (*apply_skills.HarvestReport, error)
}

// Apply publishes the skills of the chosen roles into the home of the
// chosen agents.
//
// It is a port and not the service: the screen asks what was published and
// a test decides what the answer is.
type Apply interface {
	// Apply publishes the skills and reports what it did.
	Apply(ctx context.Context) (*apply_skills.Report, error)
}

// Syncer synchronizes the configurations of already-installed agents.
//
// It is a port and not the service: the syncing screen asks what changed
// and a test decides what the answer is.
type Syncer interface {
	// Sync refreshes the installed agents and reports what it did.
	Sync(ctx context.Context) (*apply_skills.SyncReport, error)
}

// Authorization is the decision that says whether the delegation may
// happen.
type Authorization interface {
	// Decide writes the decision of the machine.
	Decide(ctx context.Context, allowed bool, reason, source string) error
	// InForce reads the decision that applies, and whether any applies.
	InForce(ctx context.Context) (allowed bool, reason string, decided bool, err error)
}

// Reports writes the artifacts of a work item: the context the chat
// produced, kept where it can be read again.
//
// It is a port and not the service: the chat asks for the artifact to be
// written, and a test decides where it goes.
type Reports interface {
	// Save writes one artifact and refreshes the board of the tree.
	Save(ctx context.Context, artifact orchdomain.Artifact) (string, error)
}

// Orchestrator is the conversational orchestrator: the provider that answers
// the person, already resolved with the model and the capabilities of its
// role.
//
// It is a port and not the provider itself: the chat asks the orchestrator to
// answer and a test can answer with whatever it wants.
type Orchestrator interface {
	// Complete answers one conversational turn and reports who answered it
	// and what it cost.
	Complete(ctx context.Context, req run_flow.ProviderRequest) (OrchestratorTurn, error)
}

// OrchestratorTurn is one answer of the conversational orchestrator.
type OrchestratorTurn struct {
	// Response is what the provider answered.
	Response run_flow.ProviderResponse
	// Provider and Model identify who answered.
	Provider string
	Model    string
	// Workspace reports that the provider can read the files of the
	// project. A provider that cannot is told so, instead of being left
	// to invent what the documentation says.
	Workspace bool
}

// ConversationScope is the work identity of a conversation (ADR 0041 D1).
// The zero value is the general thread of the workspace, which is never
// rewritten; a scope with a task id names that task's conversation. The
// lineage is optional and travels with it as caller-owned identity.
type ConversationScope struct {
	TaskID    string
	LineageID string
}

// StoredConversation is a task conversation already written in the store.
type StoredConversation struct {
	Scope     ConversationScope
	SessionID string
}

// Conversations persists the conversation of the chat: its messages and the
// session the orchestrator answers in.
//
// It is a port and not the service: the chat asks where the thread is kept,
// and a test decides where it goes.
type Conversations interface {
	// SessionID returns the conversation of a scope, opening it when it does
	// not exist. The zero scope is the general thread of the workspace.
	SessionID(ctx context.Context, scope ConversationScope) (string, error)
	// Scopes returns the task conversations already stored for the
	// workspace, most recently updated first.
	Scopes(ctx context.Context) ([]StoredConversation, error)
	// ProviderSession returns the identity of the orchestrator session of a
	// conversation. A legacy handle is returned with only its id: its owner
	// is unknown until a successful turn adopts it.
	ProviderSession(ctx context.Context, sessionID string) (*orchdomain.ProviderSession, error)
	// SetProviderSession stores the identity of the orchestrator session.
	// nil clears it.
	SetProviderSession(ctx context.Context, sessionID string, session *orchdomain.ProviderSession) error
	// CloseProviderSession retires the active provider session of a
	// conversation with a tombstone, so a dropped handle is never resumed.
	// Closing twice is a no-op (ADR 0048 D5).
	CloseProviderSession(ctx context.Context, sessionID string, cause orchdomain.SessionCloseCause) error
	// SaveMessage persists one message of the conversation with the
	// provenance of the turn that produced it.
	SaveMessage(ctx context.Context, sessionID string, msg ChatMessage, turn TurnProvenance) error
	// Messages returns the conversation of a session, in order. It is what
	// the chat shows when it opens again.
	Messages(ctx context.Context, sessionID string) ([]ChatMessage, error)
}

// Model is the state of the setup.
type Model struct {
	CapabilityImporter CapabilityImporter
	capabilityImport   *capabilityImportForm

	// Screen is the step the setup is on.
	Screen Screen

	// Previous is the step the setup came from. Kept for compatibility.
	Previous Screen

	// ScreenStack is the navigation stack for popping screens cleanly on Esc.
	ScreenStack []Screen

	// Width and Height are the size of the terminal.
	Width  int
	Height int

	// Err is the failure of the last step, shown in place of the step.
	Err error

	// Quitting tells the program to stop.
	Quitting bool

	// Detect reports the agents of the machine.
	Detect Detector

	// Config is the configuration the setup writes.
	Config Configurator

	// ModelLister asks the providers which models they offer.
	ModelLister ModelLister

	// Requirements executes a formal PDD flow and its explicit plan decisions.
	Requirements RequirementRunner

	// Catalog holds the roles.
	Catalog Roles

	// Capabilities holds the MCP servers and the skills the setup offers.
	Capabilities Capabilities

	// Manifest is where the choice of the person is recorded.
	Manifest Manifest

	// Apply publishes the skills of the chosen roles into the chosen agents.
	Apply Apply

	// Auth is the decision about the delegation.
	Auth Authorization

	// SingleProvider says the machine runs delegation through native
	// subagents of the host provider instead of the pandorx MCP server.
	// This is the in-memory selection; persisted state is read through Config.
	SingleProvider bool

	// Menu is the state of the menu.
	Menu Menu

	// Projects is the state of the registered projects hub.
	Projects ProjectsHub

	// Knowledge is the state of the global knowledge hub.
	Knowledge KnowledgeHub

	// Detection is the state of the screen that reports the agents.
	Detection Detection

	// Configurations is the state of the screen that shows the roles and
	// how much each one explains.
	Configurations Configurations

	// MCPServers is the state of the screen that offers the MCP servers.
	MCPServers       MCPServers
	capabilityPreset governance.CapabilityPreset

	// Skills is the state of the screen that offers the skills.
	Skills Skills

	// Models is the state of the screen that picks the models.
	Models Models

	// DelegationMode combines the delegation mode and its authorization.
	DelegationMode   DelegationMode
	NavigationConfig NavigationConfigurator
	// NativeAgentsConfig assigns native subagents to roles; nil hides the screen.
	NativeAgentsConfig NativeAgentsConfigurator
	// NativeProviderRoleModelsConfig configures per-(provider, role) native subagent models.
	NativeProviderRoleModelsConfig NativeProviderRoleModelsConfigurator
	// NativeOverflowConfig toggles native overflow; nil hides the choice.
	NativeOverflowConfig NativeOverflowConfigurator
	// NativeAgents is the state of the native agents screen.
	NativeAgents NativeAgentsScreen
	// NativeRoleModels is the state of the 3-step native subagent models screen.
	NativeRoleModels NativeRoleModelsScreen
	Navigation       NavigationScreen

	// Applying is the state of the screen that writes.
	Applying Applying

	// Syncing is the state of the screen that synchronizes installed agents.
	Syncing Syncing

	// Syncer is the service that synchronizes installed agents.
	Syncer Syncer

	// Providers is the state of the screen that manages provider credentials.
	Providers Providers

	// SkillsManage is the state of the screen that assigns skills per agent.
	SkillsManage SkillsManage

	// Harvester centralizes loose skills for the manage-skills screen.
	Harvester Harvester

	// SkillsDetect is the state of the screen that detects loose skills.
	SkillsDetect SkillsDetect

	// SkillsAgents is the state of the screens that assign skills per agent.
	SkillsAgents SkillsAgents
	MCPAgents    MCPAgents
	MCPAssigner  MCPAgentAssigner

	// Targets is the choice last recorded in this session; the per-agent
	// skill assignments start from its AgentSkills.
	Targets agents.ManifestTargets

	// State is what the machine already has.
	State MachineState

	// StateErr is the failure of reading that state.
	StateErr error

	// Chat is the state of the orchestrator chat and flow runner screen.
	Chat ChatState

	// Reports writes the artifacts of a work item.
	Reports Reports

	// Orchestrator answers the person in the chat, in one session that
	// every turn of the conversation shares.
	Orchestrator Orchestrator

	// Conversations persists the conversation and the orchestrator's
	// session, so the thread survives closing the chat.
	Conversations Conversations
}

// pushScreen moves to a new screen while pushing the current one onto the stack.
func (m *Model) pushScreen(target Screen) {
	m.ScreenStack = append(m.ScreenStack, m.Screen)
	m.Previous = m.Screen
	m.Screen = target
}

// popScreen returns to the previous screen on the stack, or ScreenMenu if the stack is empty.
func (m *Model) popScreen() Screen {
	if len(m.ScreenStack) > 0 {
		topIdx := len(m.ScreenStack) - 1
		popped := m.ScreenStack[topIdx]
		m.ScreenStack = m.ScreenStack[:topIdx]
		if len(m.ScreenStack) > 0 {
			m.Previous = m.ScreenStack[len(m.ScreenStack)-1]
		} else {
			m.Previous = ScreenMenu
		}
		m.Screen = popped
		return popped
	}
	m.Screen = m.Previous
	return m.Previous
}

// navigateTo navigates to a new screen pushing the current screen onto the stack.
func (m Model) navigateTo(target Screen) Model {
	m.pushScreen(target)
	return m
}

// goBack pops the screen stack and returns to the previous screen.
func (m Model) goBack() Model {
	m.popScreen()
	return m
}

// New builds the model of the setup.
func New(detector Detector) Model {
	return Model{
		Screen:         ScreenMenu,
		Detect:         detector,
		Menu:           Menu{Picker: Picker{Options: menuOptions()}},
		DelegationMode: newDelegationMode(),
		Chat:           newChatState(),
		SkillsManage:   newSkillsManage(),
	}
}

// Init satisfies tea.Model.
//
// The state of the machine is read at the start: the menu shows what is
// already configured, and a menu that shows nothing decides nothing.
func (m Model) Init() tea.Cmd {
	return m.machineStateCmd()
}

// Update satisfies tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.capabilityImport != nil {
		switch msg := msg.(type) {
		case tea.WindowSizeMsg, mcpProbeMsg, mcpServersMsg, skillsMsg, statusMsgTimeoutMsg:
		case tea.KeyMsg:
			if msg.String() != "ctrl+c" {
				return m.updateCapabilityImport(msg)
			}
		default:
			return m.updateCapabilityImport(msg)
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width, m.Height = msg.Width, msg.Height
		// The width is what the interface draws on: the paragraphs wrap to
		// it, and the field that takes the credential is as wide as the
		// terminal allows.
		if msg.Width > 20 {
			viewWidth = msg.Width
		}
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.Quitting = true
			return m, tea.Quit
		}
	}

	switch msg := msg.(type) {
	case skillsAgentsLoadedMsg:
		return m.skillsAgentsLoaded(msg)
	case skillsAgentsSyncedMsg:
		return m.skillsAgentsSynced(msg)
	case skillsDetectScanMsg:
		return m.skillsDetectScanned(msg)
	case skillsDetectRunMsg:
		return m.skillsDetectRan(msg)
	case skillsCatalogMsg:
		return m.skillsCatalogReloaded(msg)
	case machineStateMsg:
		return m.updateMachineState(msg)
	case mcpProbeMsg:
		return m.updateMCPProbe(msg)
	case mcpServersMsg:
		// The list belongs to the screen that asked for it, wherever the
		// person is: a list that arrives late is not handled by another
		// screen.
		return m.mcpServersLoaded(msg)
	case skillsMsg:
		return m.skillsLoaded(msg)
	case applyMsg:
		// The result of the apply belongs to the screen that asked for it,
		// wherever the person is.
		return m.updateApply(msg)
	case syncMsg:
		// The result of the sync belongs to the syncing screen.
		return m.updateSyncing(msg)
	case installMsg:
		return m.updateInstallMsg(msg)
	case statusMsgTimeoutMsg:
		m.MCPServers.StatusMsg = ""
		m.Skills.StatusMsg = ""
		return m, nil
	}

	switch m.Screen {
	case ScreenMenu:
		return m.updateMenu(msg)
	case ScreenDetection:
		return m.updateDetection(msg)
	case ScreenConfigurations:
		return m.updateConfigurations(msg)
	case ScreenMCPServers:
		return m.updateMCPServers(msg)
	case ScreenSkills:
		return m.updateSkills(msg)
	case ScreenModels:
		return m.updateModels(msg)
	case ScreenDelegationMode:
		return m.updateDelegationMode(msg)
	case ScreenNativeAgents:
		return m.updateNativeAgents(msg)
	case ScreenNativeRoleModels:
		return m.updateNativeRoleModels(msg)
	case ScreenNavigation:
		return m.updateNavigation(msg)
	case ScreenApplying:
		return m.updateApplying(msg)
	case ScreenSyncing:
		return m.updateSyncingKeys(msg)
	case ScreenComplete:
		return m.updateComplete(msg)
	case ScreenProviders:
		return m.updateProviders(msg)
	case ScreenSkillsManage:
		return m.updateSkillsManage(msg)
	case ScreenSkillsDetect:
		return m.updateSkillsDetect(msg)
	case ScreenSkillsAgents:
		return m.updateSkillsAgents(msg)
	case ScreenMCPAgents:
		return m.updateMCPAgents(msg)
	case ScreenChat:
		return m.updateChat(msg)
	case ScreenProjectsHub:
		return m.updateProjects(msg)
	case ScreenKnowledgeHub:
		return m.updateKnowledge(msg)
	}
	return m, nil
}

// View satisfies tea.Model.
func (m Model) View() string {
	if m.capabilityImport != nil {
		return m.viewCapabilityImport()
	}
	switch m.Screen {
	case ScreenMenu:
		return m.viewMenu()
	case ScreenDetection:
		return m.viewDetection()
	case ScreenConfigurations:
		return m.viewConfigurations()
	case ScreenMCPServers:
		return m.viewMCPServers()
	case ScreenSkills:
		return m.viewSkills()
	case ScreenModels:
		return m.viewModels()
	case ScreenDelegationMode:
		return m.viewDelegationMode()
	case ScreenNativeAgents:
		return m.viewNativeAgents()
	case ScreenNativeRoleModels:
		return m.viewNativeRoleModels()
	case ScreenNavigation:
		return m.viewNavigation()
	case ScreenApplying:
		return m.viewApplying()
	case ScreenSyncing:
		return m.viewSyncing()
	case ScreenComplete:
		return m.viewComplete()
	case ScreenProviders:
		return m.viewProviders()
	case ScreenSkillsManage:
		return m.viewSkillsManage()
	case ScreenSkillsDetect:
		return m.viewSkillsDetect()
	case ScreenSkillsAgents:
		return m.viewSkillsAgents()
	case ScreenMCPAgents:
		return m.viewMCPAgents()
	case ScreenChat:
		return m.viewChat()
	case ScreenProjectsHub:
		return m.viewProjectsHub()
	case ScreenKnowledgeHub:
		return m.viewKnowledgeHub()
	}
	return ""
}

// detectionMsg carries the result of the detection to the model.
type detectionMsg struct {
	results []agents.Detection
	err     error
}

// detectCmd asks the detector what the machine has.
//
// The detection runs in a command and not in the update, because it reads
// the machine: a screen that blocks the terminal while it does it is a
// screen that looks frozen.
func (m Model) detectCmd() tea.Cmd {
	detector := m.Detect
	return func() tea.Msg {
		if detector == nil {
			return detectionMsg{err: fmt.Errorf("no detector is available")}
		}
		results, err := detector.Detect(context.Background(), nil)
		return detectionMsg{results: results, err: err}
	}
}
