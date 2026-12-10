package tui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// modelRoles are the roles whose model the setup picks, in the order of the
// state machine.
var modelRoles = []string{"orchestrator", "implementer", "reviewer"}

// roleDescriptions say what each role does, in the words the person reads.
var roleDescriptions = map[string]string{
	"orchestrator": "Orchestrator (conversa con la persona, planifica y coordina el flujo)",
	"implementer":  "Implementador (escribe el código y valida lo que entrega)",
	"reviewer":     "Reviewer (audita seguridad, complejidad, resiliencia y SOLID)",
}

// modelsLevel is which of the three checklists the screen shows.
type modelsLevel int

const (
	// modelsLevelRoles is the checklist of the roles.
	modelsLevelRoles modelsLevel = iota
	// modelsLevelAgents is the checklist of the agents of the role being
	// configured.
	modelsLevelAgents
	// modelsLevelModels is the checklist of the models of the chosen agent.
	modelsLevelModels
	// modelsLevelEffort is the checklist of effort levels for a selected model.
	modelsLevelEffort
)

// Models is the state of the screen that picks the models.
//
// The screen has three levels: the roles, the agents that can run the role
// being configured, and the models of the chosen agent. Choosing a model goes
// back to the roles, with the role marked and its model on screen: the
// person sees the result of the choice where she takes the next one.
//
// The screen is not a wizard that walks forward: every level goes back up
// with escape, and every choice is written the moment it is made.
type Models struct {
	// Level is the checklist on screen.
	Level modelsLevel

	// Role is the role the cursor is on, in the level of the roles.
	Role int

	// Agent is the agent the cursor is on, in the level of the agents.
	Agent int

	// AgentOffset is the first visible agent index in the viewport.
	AgentOffset int

	// Model is the model the cursor is on, in the level of the models.
	Model int

	// ModelOffset is the first visible model index in the viewport.
	ModelOffset int

	// Effort is the effort level cursor index in modelsLevelEffort.
	Effort int

	// Filter is the text input for filtering models.
	Filter textinput.Model

	// Filtering indicates whether model filter input is focused.
	Filtering bool

	// Offers are the agents the catalog offers, with the models each one
	// runs.
	Offers []governance.AgentOffer

	// Chosen is the model each role uses.
	Chosen map[string]string

	// Modes maps each provider ID to its effective transport mode ("cli" or "api").
	Modes map[string]string

	// Source says where the models of the agent on screen came from.
	Source governance.ModelSource

	// SourceErr is why the source did not answer. The list on screen is
	// the catalog of pandorx, and the screen says so.
	SourceErr error

	// Consulting is true while the source of the agent is being asked.
	Consulting bool

	// DirectFulfillment says whether the orchestrator answers the person
	// without going through the implementer. The screen of the models
	// does not decide it, and it keeps the decision the machine has.
	DirectFulfillment bool

	// AllowModelOverride says whether MCP delegate can dynamically pick a model.
	AllowModelOverride bool

	// Err is the failure of the last read or write.
	Err error

	// SettingKey indicates if user is currently entering an API key.
	SettingKey bool

	// KeyProvider is which provider the key belongs to: "gemini", "claude",
	// "openai" or "minimax".
	KeyProvider string

	// KeyInput is the input field for the API key.
	KeyInput textinput.Model
}

// modelsMsg carries the catalog of models and the assignments of the roles.
type modelsMsg struct {
	offers      []governance.AgentOffer
	assignments governance.RoleAssignments
	modes       map[string]string
	err         error
}

// agentModelsMsg carries the answer of a provider about its models.
//
// The answer belongs to the agent it is about: a person who changed her mind
// and went back to another agent does not get the list of the one she left.
type agentModelsMsg struct {
	agent  string
	models []governance.ModelOffer
	source governance.ModelSource
	err    error
}

// keySavedMsg is sent after an API key is stored.
type keySavedMsg struct {
	provider string
	err      error
}

// updateModels handles the messages of the models screen.
func (m Model) updateModels(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case modelsMsg:
		m.Models.Offers = msg.offers
		m.Models.Err = msg.err
		m.Models.Chosen = chosenModels(msg.assignments)
		m.Models.Modes = msg.modes
		m.Models.DirectFulfillment = msg.assignments.DirectFulfillment
		m.Models.AllowModelOverride = msg.assignments.AllowModelOverride
		// The offers that arrive can be fewer than the ones the cursor
		// was on: the cursor of the agent is clamped to what arrived.
		// The level and the place of the person are kept: a catalog that
		// is reloaded —because a credential was saved or removed— does
		// not throw her back to the first line.
		m.Models.Agent = walkCursor(m.Models.Agent, 0, len(m.Models.Offers))
		m.Models.AgentOffset, _, _ = window(m.Models.Agent, m.Models.AgentOffset, len(m.Models.Offers), m.modelsVisibleRows())
		m.Models.Model = walkCursor(m.Models.Model, 0, len(m.currentModels()))
		m.Models.ModelOffset, _, _ = window(m.Models.Model, m.Models.ModelOffset, len(m.currentModels()), m.modelsVisibleRows())
		// The list on screen is the catalog of pandorx now, and the
		// origin says so: an origin that still named the API would be
		// naming a list that is not on the screen.
		m.Models.Source = governance.ModelSource{ID: "pandorx", Label: "catálogo de pandorx"}
		m.Models.SourceErr = nil
		m.Models.Consulting = false
		return m, nil

	case agentModelsMsg:
		if msg.agent != m.currentAgent() {
			// The answer is for another agent: the person is elsewhere.
			// The consultation of the agent she is on goes on.
			return m, nil
		}
		m.Models.Consulting = false
		if msg.err != nil {
			// The source did not answer: the list on screen is the
			// catalog of pandorx, and the screen says so.
			m.Models.Source = governance.ModelSource{ID: "pandorx", Label: "catálogo de pandorx"}
			m.Models.SourceErr = msg.err
			return m, nil
		}
		m.Models.Source = msg.source
		m.Models.SourceErr = nil
		for i, offer := range m.Models.Offers {
			if offer.Agent != msg.agent {
				continue
			}
			m.Models.Offers[i].Models = governance.MergeOffers(offer, msg.models)
		}
		// The list that arrived can be shorter than the one that was
		// there: the cursor is clamped to what arrived, or it would
		// select nothing.
		m.Models.Model = walkCursor(m.Models.Model, 0, len(m.currentModels()))
		m.Models.ModelOffset, _, _ = window(m.Models.Model, m.Models.ModelOffset, len(m.currentModels()), m.modelsVisibleRows())
		return m, nil

	case keySavedMsg:
		if msg.err != nil {
			m.Models.Err = msg.err
			return m, nil
		}
		m.Models.SettingKey = false
		m.Models.KeyInput.Reset()
		// Reload state and models catalog
		return m, tea.Batch(m.machineStateCmd(), m.modelsCmd())

	case tea.KeyMsg:
		// If currently entering an API key
		if m.Models.SettingKey {
			switch msg.String() {
			case "esc":
				m.Models.SettingKey = false
				m.Models.KeyInput.Reset()
				return m, nil
			case "enter":
				val := strings.TrimSpace(m.Models.KeyInput.Value())
				if val != "" {
					return m, m.saveKeyCmd(m.Models.KeyProvider, val)
				}
				m.Models.SettingKey = false
				return m, nil
			}
			var cmd tea.Cmd
			m.Models.KeyInput, cmd = m.Models.KeyInput.Update(msg)
			return m, cmd
		}

		// If currently filtering models in modelsLevelModels
		if m.Models.Level == modelsLevelModels && m.Models.Filtering {
			switch msg.String() {
			case "esc":
				m.Models.Filtering = false
				m.Models.Filter.Blur()
				return m, nil
			case "enter":
				m.Models.Filtering = false
				m.Models.Filter.Blur()
				return m, nil
			case "up":
				m.moveModelsCursor(-1)
				return m, nil
			case "down":
				m.moveModelsCursor(1)
				return m, nil
			}
			var cmd tea.Cmd
			prevVal := m.Models.Filter.Value()
			m.Models.Filter, cmd = m.Models.Filter.Update(msg)
			if m.Models.Filter.Value() != prevVal {
				m.Models.Model = 0
				m.Models.ModelOffset = 0
			}
			return m, cmd
		}

		switch msg.String() {
		case "esc":
			return m.leaveModels()
		case "/":
			if m.Models.Level == modelsLevelModels {
				m.Models.Filtering = true
				m.Models.Filter.Focus()
				return m, nil
			}
		case "p":
			m.Screen = ScreenProviders
			m.Previous = ScreenModels
			return m, nil
		case "1", "g":
			// Configure Gemini API key
			return m.startKeyInput("gemini")
		case "2", "c":
			// Configure Claude API key
			return m.startKeyInput("claude")
		case "3":
			// Configure OpenAI API key
			return m.startKeyInput("openai")
		case "4", "m":
			// Configure MiniMax API key
			return m.startKeyInput("minimax")
		case "o":
			if m.Models.Level == modelsLevelRoles {
				m.Models.AllowModelOverride = !m.Models.AllowModelOverride
				if err := m.persistChosen(); err != nil {
					m.Models.Err = err
				}
				return m, nil
			}
			return m.startKeyInput("openai")
		case "x", "del", "backspace":
			// The credential belongs to the model under the cursor, and
			// the cursor is on a model only in the level of the models.
			if m.Models.Level != modelsLevelModels {
				return m, nil
			}
			provider, ok := m.selectedProvider()
			if !ok {
				return m, nil
			}
			// A runtime that carries its own session has no credential
			// to remove: there is nothing to delete.
			if _, needed := governance.CredentialFor(provider); !needed {
				return m, nil
			}
			return m, m.deleteKeyCmd(provider)
		case "up", "k":
			m.moveModelsCursor(-1)
			return m, nil
		case "down", "j":
			m.moveModelsCursor(1)
			return m, nil
		case "pgup":
			m.moveModelsCursor(-m.modelsVisibleRows())
			return m, nil
		case "pgdown":
			m.moveModelsCursor(m.modelsVisibleRows())
			return m, nil
		case "enter":
			return m.chooseModel()
		}
	}
	return m, nil
}

// leaveModels goes one level up, and leaves the screen from the roles.
func (m Model) leaveModels() (tea.Model, tea.Cmd) {
	switch m.Models.Level {
	case modelsLevelEffort:
		m.Models.Level = modelsLevelModels
		return m, nil
	case modelsLevelModels:
		if m.Models.Filtering {
			m.Models.Filtering = false
			m.Models.Filter.Blur()
			return m, nil
		}
		if m.Models.Filter.Value() != "" {
			m.Models.Filter.Reset()
			m.Models.Model = 0
			m.Models.ModelOffset = 0
			return m, nil
		}
		m.Models.Level = modelsLevelAgents
		return m, nil
	case modelsLevelAgents:
		m.Models.Level = modelsLevelRoles
		return m, nil
	default:
		m.popScreen()
		m.Models = Models{}
		return m, nil
	}
}

// chooseModel acts on the level the screen is on.
//
// On the roles it opens the agents, on the agents it opens the models, and on
// the models it keeps the one under the cursor for the role being configured.
func (m Model) chooseModel() (tea.Model, tea.Cmd) {
	switch m.Models.Level {
	case modelsLevelRoles:
		m.Models.Level = modelsLevelAgents
		m.Models.Agent = m.agentOfRole()
		m.Models.AgentOffset, _, _ = window(m.Models.Agent, 0, len(m.Models.Offers), m.modelsVisibleRows())
		return m, nil
	case modelsLevelAgents:
		offer, ok := m.currentOffer()
		if !ok {
			return m, nil
		}
		m.Models.Level = modelsLevelModels
		m.Models.Filtering = false
		m.Models.Filter = textinput.New()
		m.Models.Filter.Placeholder = "escribe para filtrar modelos..."
		m.Models.Filter.Prompt = "/ "
		m.Models.Model = m.modelOfRole()
		m.Models.ModelOffset, _, _ = window(m.Models.Model, 0, len(m.filteredGroupedModels()), m.modelsVisibleRows())
		m.Models.Source = governance.ModelSource{}
		m.Models.SourceErr = nil
		m.Models.Consulting = true
		return m, m.agentModelsCmd(offer.Agent, offer.Provider)
	case modelsLevelModels:
		gm, ok := m.selectedGroupedModel()
		if !ok {
			return m, nil
		}
		if gm.HasEfforts() {
			m.Models.Level = modelsLevelEffort
			m.Models.Effort = m.effortOfRole()
			return m, nil
		}
		return m.confirmChosenModel(gm.Entry.ID, gm.Entry)
	case modelsLevelEffort:
		eff, ok := m.selectedEffort()
		if !ok {
			return m, nil
		}
		return m.confirmChosenModel(eff.Entry.ID, eff.Entry)
	}
	return m, nil
}

// confirmChosenModel persists the selected model for the active role and returns to roles.
func (m Model) confirmChosenModel(model string, entry governance.ModelCatalogEntry) (tea.Model, tea.Cmd) {
	if model == "" {
		return m, nil
	}
	role := m.currentRole()
	if role == "" {
		return m, nil
	}
	if m.Models.Chosen == nil {
		m.Models.Chosen = map[string]string{}
	}
	if err := m.registerChosen(entry); err != nil {
		m.Models.Err = err
		return m, nil
	}
	previous := m.Models.Chosen[role]
	m.Models.Chosen[role] = model
	if err := m.persistChosen(); err != nil {
		m.Models.Chosen[role] = previous
		m.Models.Err = err
		return m, nil
	}
	m.Models.Err = nil
	m.Models.Level = modelsLevelRoles
	return m, nil
}
