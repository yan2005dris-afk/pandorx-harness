package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// checklistStub is a configuration that offers the models of four agents and
// records what the screen writes.
type checklistStub struct {
	available  []governance.ModelCatalogEntry
	configured governance.RoleAssignments
	written    []governance.RoleAssignments
	writeErr   error
	lister     *checklistLister
	registered []governance.ModelCatalogEntry
}

func (s *checklistStub) SetAPIKey(context.Context, string, string) error { return nil }

func (s *checklistStub) DeleteAPIKey(context.Context, string) error { return nil }

func (s *checklistStub) GetAPIKey(context.Context, string) (string, error) { return "", nil }

func (s *checklistStub) GetRoleAssignments(context.Context) (governance.RoleAssignments, error) {
	return s.configured, nil
}

func (s *checklistStub) GetConfiguredRoleAssignments(context.Context) (governance.RoleAssignments, error) {
	return s.configured, nil
}

func (s *checklistStub) SetRoleAssignments(_ context.Context, a governance.RoleAssignments) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	s.written = append(s.written, a)
	s.configured = a
	return nil
}

func (s *checklistStub) GetCombinedCatalog(context.Context) ([]governance.ModelCatalogEntry, error) {
	return s.available, nil
}

func (s *checklistStub) GetAvailableModels(context.Context) ([]governance.ModelCatalogEntry, error) {
	return s.available, nil
}

// AddCustomModel registers a model the machine does not know.
func (s *checklistStub) AddCustomModel(_ context.Context, entry governance.ModelCatalogEntry) error {
	s.registered = append(s.registered, entry)
	return nil
}

// GetProviderMode / SetProviderMode are not exercised by the models
// checklist screen: they are no-op here to satisfy the Configurator port.
func (s *checklistStub) GetProviderMode(context.Context, string) (string, error)  { return "", nil }
func (s *checklistStub) SetProviderMode(context.Context, string, string) error    { return nil }
func (s *checklistStub) GetMultiProviderDelegation(context.Context) (bool, error) { return true, nil }
func (s *checklistStub) SetMultiProviderDelegation(context.Context, bool) error   { return nil }

// The screen asks the source of the agent when the person opens its models.
func (s *checklistStub) List(_ context.Context, agent string, _ string) ([]governance.ModelOffer, governance.ModelSource, error) {
	if s.lister == nil {
		return nil, governance.ModelSource{}, fmt.Errorf("no source of models is available")
	}
	return s.lister.List(context.Background(), agent, "")
}

// checklistLister answers with the models an agent offers.
type checklistLister struct {
	models map[string][]governance.ModelOffer
	source governance.ModelSource
	err    error
}

func (l *checklistLister) List(_ context.Context, agent string, _ string) ([]governance.ModelOffer, governance.ModelSource, error) {
	if l.err != nil {
		return nil, governance.ModelSource{}, l.err
	}
	if models, ok := l.models[agent]; ok {
		return models, l.source, nil
	}
	return l.models["*"], l.source, nil
}

// checklistLister answers with the same models the catalog offers.
func defaultLister() *checklistLister {
	return &checklistLister{
		source: governance.ModelSource{ID: "prueba", Label: "la fuente de la prueba", Live: true},
		models: map[string][]governance.ModelOffer{
			"*": {
				{ID: "claude-opus-4-8"},
				{ID: "gpt-6.1-sol"},
				{ID: "gemini-3.1-pro"},
				{ID: "minimax-m3"},
				{ID: "MiniMax-M3.1-Flash"},
			},
		},
	}
}

// modelsAnswered applies the answer of the provider about its models.
func modelsAnswered(t *testing.T, m Model) Model {
	t.Helper()
	offer, ok := m.currentOffer()
	if !ok {
		t.Fatal("the screen has no agent chosen")
	}
	up, _ := m.Update(m.agentModelsCmd(offer.Agent, offer.Provider)())
	return up.(Model)
}

// checklistCatalog is the catalog the tests offer: one model per agent, and
// a second one for MiniMax Code.
func checklistCatalog() []governance.ModelCatalogEntry {
	return []governance.ModelCatalogEntry{
		{ID: "claude-opus-4-8", Provider: governance.ProviderClaude, Agent: governance.AgentClaude},
		{ID: "gpt-6.1-sol", Provider: governance.ProviderCodex, Agent: governance.AgentCodex},
		{ID: "gemini-3.1-pro", Provider: governance.ProviderAntigravity, Agent: governance.AgentAntigravity},
		{ID: "minimax-m3", Provider: governance.ProviderMiniMax, Agent: governance.AgentMCode},
		{ID: "MiniMax-M3.1-Flash", Provider: governance.ProviderMiniMax, Agent: governance.AgentMCode},
	}
}

// modelsLoaded opens the screen of the models with the answer of the catalog.
//
// The width of the terminal is fixed for the test: the interface wraps its
// lines to the width of the terminal, and a wrapped model id would hide it
// from the assertions.
func modelsLoaded(t *testing.T, m Model) Model {
	t.Helper()
	previous := viewWidth
	viewWidth = 80
	t.Cleanup(func() { viewWidth = previous })
	up, _ := m.Update(m.modelsCmd()())
	return up.(Model)
}

// modelsKey presses a key in the screen of the models.
func modelsKey(t *testing.T, m Model, k tea.KeyType) Model {
	t.Helper()
	up, _ := m.Update(tea.KeyMsg{Type: k})
	return up.(Model)
}

// flat is the view without the line breaks the terminal wraps it with.
//
// The interface wraps its lines to the width of the terminal, and a phrase
// that the wrap cuts in two is a phrase a test cannot look for.
func flat(view string) string {
	return strings.Join(strings.Fields(view), " ")
}

// TestTheScreenWalksRolesAgentsAndModels proves that the screen is a
// checklist of three levels: the roles, the agents of the role, and the
// models of the agent.
func TestTheScreenWalksRolesAgentsAndModels(t *testing.T) {
	m := New(nil)
	m.Config = &checklistStub{available: checklistCatalog()}
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	if m.Models.Level != modelsLevelRoles {
		t.Fatalf("the screen opened at level %v, want the roles", m.Models.Level)
	}
	view := m.View()
	for _, role := range modelRoles {
		if !strings.Contains(view, role) {
			t.Fatalf("the screen does not offer the role %q:\n%s", role, view)
		}
	}

	m = modelsKey(t, m, tea.KeyEnter)
	if m.Models.Level != modelsLevelAgents {
		t.Fatalf("the screen moved to level %v, want the agents", m.Models.Level)
	}
	view = m.View()
	for _, agent := range []string{"claude", "codex", "antigravity", "mcode"} {
		if !strings.Contains(view, agent) {
			t.Fatalf("the screen does not offer the agent %q:\n%s", agent, view)
		}
	}

	// The cursor is on the second agent: its models are the ones on offer.
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyEnter)
	if m.Models.Level != modelsLevelModels {
		t.Fatalf("the screen moved to level %v, want the models", m.Models.Level)
	}
	// The screen asks the source of the agent before it shows its models.
	if !m.Models.Consulting {
		t.Fatal("the screen did not ask the source of the agent")
	}
	m = modelsAnswered(t, m)
	view = m.View()
	if !strings.Contains(view, "gpt-6.1-sol") {
		t.Fatalf("the screen does not offer the models of the agent:\n%s", view)
	}
	if strings.Contains(view, "minimax-m3") {
		t.Fatalf("the screen offers the models of another agent:\n%s", view)
	}

	// Escape goes up one level at a time.
	m = modelsKey(t, m, tea.KeyEsc)
	if m.Models.Level != modelsLevelAgents {
		t.Fatalf("escape moved the screen to level %v, want the agents", m.Models.Level)
	}
	m = modelsKey(t, m, tea.KeyEsc)
	if m.Models.Level != modelsLevelRoles {
		t.Fatalf("escape moved the screen to level %v, want the roles", m.Models.Level)
	}
}

// TestChoosingAModelWritesTheAssignment proves that choosing a model writes
// the assignment of the role at once, and that the screen goes back to the
// roles with the role marked.
func TestChoosingAModelWritesTheAssignment(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog()}
	stub.configured.DirectFulfillment = true
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// roles -> agents -> the models of MiniMax Code
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)
	m = modelsKey(t, m, tea.KeyEnter)

	if m.Models.Level != modelsLevelRoles {
		t.Fatalf("the screen stayed at level %v, want the roles", m.Models.Level)
	}
	if len(stub.written) != 1 {
		t.Fatalf("the choice was written %d times, want 1", len(stub.written))
	}
	if stub.written[0].OrchestratorModel != "minimax-m3" {
		t.Fatalf("the orchestrator model written is %q, want %q",
			stub.written[0].OrchestratorModel, "minimax-m3")
	}
	// The screen of the models does not decide the fulfillment: it keeps
	// the decision the machine has.
	if !stub.written[0].DirectFulfillment {
		t.Fatal("the choice of the screen erased the direct fulfillment")
	}
	view := m.View()
	if !strings.Contains(view, "[x] orchestrator") {
		t.Fatalf("the role that was configured is not marked:\n%s", view)
	}
	if !strings.Contains(view, "minimax-m3") {
		t.Fatalf("the screen does not show the model of the role:\n%s", view)
	}
}

// TestTheScreenShowsTheModelTheRoleAlreadyHas proves that the screen reads
// what the machine has: the roles that were configured before are marked.
func TestTheScreenShowsTheModelTheRoleAlreadyHas(t *testing.T) {
	stub := &checklistStub{
		available:  checklistCatalog(),
		configured: governance.RoleAssignments{OrchestratorModel: "claude-opus-4-8"},
	}
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	view := m.View()
	if !strings.Contains(view, "[x] orchestrator") {
		t.Fatalf("the role that was configured is not marked:\n%s", view)
	}
	if !strings.Contains(view, "claude-opus-4-8") {
		t.Fatalf("the screen does not show the model the role already has:\n%s", view)
	}
	if !strings.Contains(view, "[ ] implementer") {
		t.Fatalf("the role nobody configured is marked:\n%s", view)
	}
}

// TestTheChosenModelIsTheOneOnScreen proves that the id the screen writes is
// the id the person saw: there is no translation between what is shown and
// what runs.
func TestTheChosenModelIsTheOneOnScreen(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog()}
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)

	// The second model of the agent is the one the cursor is on.
	m = modelsKey(t, m, tea.KeyDown)
	shown := m.selectedModel()
	if shown != "MiniMax-M3.1-Flash" {
		t.Fatalf("the model under the cursor is %q, want %q", shown, "MiniMax-M3.1-Flash")
	}
	m = modelsKey(t, m, tea.KeyEnter)

	if len(stub.written) != 1 {
		t.Fatalf("the choice was written %d times, want 1", len(stub.written))
	}
	if stub.written[0].OrchestratorModel != shown {
		t.Fatalf("the model written is %q, want the one on screen %q",
			stub.written[0].OrchestratorModel, shown)
	}
}

// TestAFailedWriteKeepsTheModelOfTheRole proves that a screen that cannot
// save says so, and does not pretend the choice happened.
func TestAFailedWriteKeepsTheModelOfTheRole(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog(), writeErr: context.DeadlineExceeded}
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)
	m = modelsKey(t, m, tea.KeyEnter)

	if m.Models.Err == nil {
		t.Fatal("the failure of the write is not shown")
	}
	if m.Models.Chosen["orchestrator"] != "" {
		t.Fatalf("the role kept the model it could not save: %q", m.Models.Chosen["orchestrator"])
	}
}

// TestAFailureOfTheWriteDoesNotBlockTheScreenForever proves that a choice
// that succeeds clears the failure of the previous one: the screen shows the
// failure instead of the checklist, and a screen that keeps showing an old
// failure says nothing about the machine.
func TestAFailureOfTheWriteDoesNotBlockTheScreenForever(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog(), writeErr: context.DeadlineExceeded}
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	if m.Models.Err == nil {
		t.Fatal("the failure of the write is not shown")
	}

	// The machine writes now.
	stub.writeErr = nil
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)
	m = modelsKey(t, m, tea.KeyEnter)
	if m.Models.Err != nil {
		t.Fatalf("the screen still shows the old failure: %v", m.Models.Err)
	}
	if !strings.Contains(m.View(), "orchestrator") {
		t.Fatalf("the screen does not show the checklist:\n%s", m.View())
	}
}

// TestTheCredentialOfAModelIsOnlyRemovedFromTheLevelOfTheModels proves that
// the key that removes a credential does nothing outside the level of the
// models: on the roles there is no model under the cursor to remove.
func TestTheCredentialOfAModelIsOnlyRemovedFromTheLevelOfTheModels(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog()}
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = up.(Model)
	if m.Models.Err != nil {
		t.Fatalf("the key that removes a credential did something on the roles: %v", m.Models.Err)
	}
	if m.Models.Level != modelsLevelRoles {
		t.Fatalf("the screen moved to level %v, want the roles", m.Models.Level)
	}
}

// TestARoleWhoseModelIsNotOnOfferIsShownWithoutIt proves that a role whose
// model the machine cannot offer is shown without a model.
//
// The credential behind the model can be gone while the assignment stays on
// disk. The screen shows what can be run, and the assignment is not lost: it
// is still what the machine has.
func TestARoleWhoseModelIsNotOnOfferIsShownWithoutIt(t *testing.T) {
	stub := &checklistStub{
		available:  checklistCatalog(),
		configured: governance.RoleAssignments{OrchestratorModel: "claude-opus-4-8"},
	}
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// The credential behind the model is gone: the model is not on offer.
	stub.available = []governance.ModelCatalogEntry{
		{ID: "minimax-m3", Provider: governance.ProviderMiniMax, Agent: governance.AgentMCode},
	}
	m = modelsLoaded(t, m)

	view := m.View()
	if strings.Contains(flat(view), "claude-opus-4-8") {
		t.Fatalf("the screen shows a model the machine cannot offer:\n%s", view)
	}
	if !strings.Contains(view, "[ ] orchestrator") {
		t.Fatalf("the role without an offerable model is marked:\n%s", view)
	}
	// The assignment of the machine is still there.
	if stub.configured.OrchestratorModel != "claude-opus-4-8" {
		t.Fatalf("the assignment of the machine was lost: %q", stub.configured.OrchestratorModel)
	}
}

// TestAReloadKeepsThePlaceOfThePerson proves that a catalog that is reloaded
// does not throw the person back to the first line.
//
// The catalog is reloaded when a credential is saved or removed, and the
// person is in the middle of a choice.
func TestAReloadKeepsThePlaceOfThePerson(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog()}
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// The person is in the level of the agents, on the third one.
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	if m.Models.Level != modelsLevelAgents || m.Models.Agent != 2 {
		t.Fatalf("the person is at level %v, agent %d", m.Models.Level, m.Models.Agent)
	}

	// The catalog is reloaded.
	m = modelsLoaded(t, m)
	if m.Models.Level != modelsLevelAgents {
		t.Fatalf("the reload moved the screen to level %v, want the agents", m.Models.Level)
	}
	if m.Models.Agent != 2 {
		t.Fatalf("the reload moved the cursor to the agent %d, want the third", m.Models.Agent)
	}
}

// TestTheFailureIsShownWithTheKeysOfTheLevel proves that the failure of the
// screen carries the keys of the level the person is on, and not the keys of
// another screen.
func TestTheFailureIsShownWithTheKeysOfTheLevel(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog(), writeErr: context.DeadlineExceeded}
	m := New(nil)
	m.Config = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)
	m = modelsKey(t, m, tea.KeyEnter)

	view := m.View()
	if !strings.Contains(view, "pandorx - roles y modelos") {
		t.Fatalf("the failure carries the title of another screen:\n%s", view)
	}
	if !strings.Contains(flat(view), "[Esc] volver a los agentes") {
		t.Fatalf("the failure does not carry the keys of the level:\n%s", view)
	}
}

// TestTheAgentsWithoutAnAdapterSayIt proves that the screen says which agents
// pandorx cannot execute.
//
// The label is the visible half of the refusal: a runtime without an adapter
// that the screen does not mark is a runtime a person chooses without
// knowing. OpenAI is selectable in the catalog and has no run_flow adapter.
func TestTheAgentsWithoutAnAdapterSayIt(t *testing.T) {
	m := New(nil)
	m.Config = &checklistStub{available: []governance.ModelCatalogEntry{
		{ID: "gpt-4o", Provider: governance.ProviderOpenAI, Agent: "openai"},
	}}
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	m = modelsKey(t, m, tea.KeyEnter)
	view := m.View()
	if !strings.Contains(flat(view), "sin adapter de ejecución") {
		t.Fatalf("the screen does not say that OpenAI cannot be executed:\n%s", view)
	}
	if !strings.Contains(view, "openai") {
		t.Fatalf("the screen does not offer OpenAI:\n%s", view)
	}
}

// TestTheLiveListWinsOverTheCuratedOne proves that the models the provider
// reports are the ones the person sees.
//
// The catalog of pandorx is the fallback: when the provider answers, its
// answer is the list.
func TestTheLiveListWinsOverTheCuratedOne(t *testing.T) {
	stub := &checklistStub{
		available: checklistCatalog(),
		lister: &checklistLister{
			source: governance.ModelSource{ID: "prueba", Label: "la fuente de la prueba", Live: true},
			models: map[string][]governance.ModelOffer{
				governance.AgentMCode: {{ID: "MiniMax-M3"}, {ID: "MiniMax-M2.7-highspeed"}},
			},
		},
	}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// The cursor walks to the agent of MiniMax Code.
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)

	view := flat(m.View())
	if !strings.Contains(view, "MiniMax-M2.7-highspeed") {
		t.Fatalf("the screen does not offer the model the provider reported:\n%s", m.View())
	}
	if strings.Contains(view, "MiniMax-M3.1-Flash") {
		t.Fatalf("the screen offers a model the provider did not report:\n%s", m.View())
	}
	if !strings.Contains(view, "la fuente de la prueba") {
		t.Fatalf("the screen does not say where the list came from:\n%s", m.View())
	}
}

// TestTheFallbackSaysWhereTheListCameFrom proves that a source that does not
// answer leaves the catalog of pandorx on the screen, and that the screen
// says the list is not from the provider.
func TestTheFallbackSaysWhereTheListCameFrom(t *testing.T) {
	stub := &checklistStub{
		available: checklistCatalog(),
		lister:    &checklistLister{err: context.DeadlineExceeded},
	}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)

	view := flat(m.View())
	if !strings.Contains(view, "catálogo de pandorx") {
		t.Fatalf("the screen does not say that the list is the catalog of pandorx:\n%s", m.View())
	}
	if !strings.Contains(view, "la consulta no respondió") {
		t.Fatalf("the screen does not say why the list is not from the provider:\n%s", m.View())
	}
	if !strings.Contains(view, "claude-opus-4-8") {
		t.Fatalf("the fallback does not offer the catalog of pandorx:\n%s", m.View())
	}
}

// TestTheScreenOffersTheAgentsTheMachineCanPayFor proves that the screen
// offers the agents the catalog of the machine offers.
//
// The rule of the credential is not decided here: `GetAvailableModels` says
// which agents the machine can use, and this test proves that the screen
// offers exactly the ones it is given. The rule itself is proved in
// `manage_config`.
func TestTheScreenOffersTheAgentsTheMachineCanPayFor(t *testing.T) {
	stub := &checklistStub{
		available: []governance.ModelCatalogEntry{
			{ID: "gemini-3.1-pro", Provider: governance.ProviderAntigravity, Agent: governance.AgentAntigravity},
		},
		lister: defaultLister(),
	}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	m = modelsKey(t, m, tea.KeyEnter)
	view := flat(m.View())
	if strings.Contains(view, "claude") {
		t.Fatalf("the screen offers an agent the machine cannot pay for:\n%s", m.View())
	}
	if !strings.Contains(view, "antigravity") {
		t.Fatalf("the screen does not offer the agent that carries its own session:\n%s", m.View())
	}
}

// TestTheAnswerOfAnotherAgentDoesNotStopTheConsultation proves that a late
// answer does not stop the consultation of the agent the person is on.
//
// The answer of an agent the person left is not hers: clearing the
// consultation would leave her with a list without an origin, which is the
// thing she cannot trust.
func TestTheAnswerOfAnotherAgentDoesNotStopTheConsultation(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog(), lister: defaultLister()}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// The person opens the models of the agent under the cursor.
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	if !m.Models.Consulting {
		t.Fatal("the screen did not ask the source of the agent")
	}

	// The answer of another agent arrives late.
	up, _ := m.Update(agentModelsMsg{
		agent:  "otro-agente",
		source: governance.ModelSource{ID: "otro", Label: "otra fuente", Live: true},
	})
	m = up.(Model)

	if !m.Models.Consulting {
		t.Fatal("the answer of another agent stopped the consultation of the one on screen")
	}
	if m.Models.Source.Label != "" {
		t.Fatalf("the screen took the origin of another agent: %+v", m.Models.Source)
	}
}

// TestTheCursorStaysInsideTheListThatArrived proves that the cursor follows
// the list that arrived.
//
// The live list can be shorter than the curated one: a cursor left outside it
// selects nothing, and the person is left with a screen that does not
// answer.
func TestTheCursorStaysInsideTheListThatArrived(t *testing.T) {
	stub := &checklistStub{
		available: checklistCatalog(),
		lister: &checklistLister{
			source: governance.ModelSource{ID: "prueba", Label: "la fuente de la prueba", Live: true},
			models: map[string][]governance.ModelOffer{
				governance.AgentMCode: {{ID: "MiniMax-M3"}},
			},
		},
	}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// The cursor walks to MiniMax Code and opens its models.
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyEnter)

	// The cursor is on the second model of the curated list.
	m = modelsKey(t, m, tea.KeyDown)
	if m.Models.Model != 1 {
		t.Fatalf("the cursor is at %d, want the second model", m.Models.Model)
	}

	m = modelsAnswered(t, m)

	if m.Models.Model != 0 {
		t.Fatalf("the cursor is at %d, want the only model that arrived", m.Models.Model)
	}
	if got := m.selectedModel(); got != "MiniMax-M3" {
		t.Fatalf("the cursor selects %q, want the model that arrived", got)
	}
}

// TestTheModelThePersonChoseIsTheModelThatRuns proves that a live id that
// pandorx had retired keeps its id.
//
// The provider is serving the model right now: the id the person sees is the
// id that has to run. The machine records it as one of its own models, or the
// migration of the retired ids renames it behind her back.
func TestTheModelThePersonChoseIsTheModelThatRuns(t *testing.T) {
	stub := &checklistStub{
		available: checklistCatalog(),
		lister: &checklistLister{
			source: governance.ModelSource{ID: "prueba", Label: "la fuente de la prueba", Live: true},
			models: map[string][]governance.ModelOffer{
				governance.AgentClaude: {{ID: "claude-3-5-haiku-20241022"}},
			},
		},
	}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// The person opens the models of Claude Code and chooses the model the
	// provider is serving.
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)
	m = modelsKey(t, m, tea.KeyEnter)

	if len(stub.registered) != 1 {
		t.Fatalf("the machine registered %d models, want the one the person chose", len(stub.registered))
	}
	if stub.registered[0].ID != "claude-3-5-haiku-20241022" {
		t.Fatalf("the machine registered %q", stub.registered[0].ID)
	}
	if stub.registered[0].Agent != governance.AgentClaude {
		t.Errorf("the registered model has no agent: %+v", stub.registered[0])
	}
	if m.Models.Chosen["orchestrator"] != "claude-3-5-haiku-20241022" {
		t.Fatalf("the chosen model is %q", m.Models.Chosen["orchestrator"])
	}
	// And the machine runs the model the person chose: the read of the
	// configuration gives back the same id.
	machine := governance.Config{
		RoleAssignments: stub.written[0],
		CustomModels:    stub.registered,
	}
	read := machine.ConfiguredRoleAssignments().OrchestratorModel
	if read != "claude-3-5-haiku-20241022" {
		t.Fatalf("the person chose %q and the machine runs %q",
			m.Models.Chosen["orchestrator"], read)
	}
}

// TestTheModelTheMachineAlreadyKnowsIsNotRegisteredAgain proves that a model
// the machine knows is not registered twice.
//
// The machine already knows it, so the migration already leaves it alone.
func TestTheModelTheMachineAlreadyKnowsIsNotRegisteredAgain(t *testing.T) {
	stub := &checklistStub{
		available: checklistCatalog(),
		lister: &checklistLister{
			source: governance.ModelSource{ID: "prueba", Label: "la fuente de la prueba", Live: true},
			models: map[string][]governance.ModelOffer{
				governance.AgentClaude: {{ID: "claude-opus-4-8"}},
			},
		},
	}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)
	m = modelsKey(t, m, tea.KeyEnter)

	if len(stub.registered) != 0 {
		t.Fatalf("the machine registered %d models, want none", len(stub.registered))
	}
}

// TestTheChosenLiveIdIsRegisteredInTheMachine proves that a model the machine
// does not know is registered when the person chooses it.
//
// The source of the agent answers with ids the catalog of pandorx does not
// have. The assignment of a role stores an id, and the runtime is deduced
// from the catalog: an id nobody registered is a role that cannot resolve,
// and the machine would refuse to start with "references unknown model".
func TestTheChosenLiveIdIsRegisteredInTheMachine(t *testing.T) {
	stub := &checklistStub{
		available: checklistCatalog(),
		lister: &checklistLister{
			source: governance.ModelSource{ID: "prueba", Label: "la fuente de la prueba", Live: true},
			models: map[string][]governance.ModelOffer{
				governance.AgentAntigravity: {{ID: "gemini-4-argon-high", DisplayName: "Gemini 4 Argon (High)"}},
			},
		},
	}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// The person opens the models of Antigravity and chooses the one the
	// agent is serving.
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyDown)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)
	m = modelsKey(t, m, tea.KeyEnter)

	if len(stub.registered) != 1 {
		t.Fatalf("the machine registered %d models, want the one the person chose", len(stub.registered))
	}
	if stub.registered[0].ID != "gemini-4-argon-high" {
		t.Fatalf("the machine registered %q", stub.registered[0].ID)
	}
	if stub.registered[0].Provider != governance.ProviderAntigravity {
		t.Errorf("the registered model has no runtime: %+v", stub.registered[0])
	}
	if stub.registered[0].Agent != governance.AgentAntigravity {
		t.Errorf("the registered model has no agent: %+v", stub.registered[0])
	}
	if stub.registered[0].DisplayName != "Gemini 4 Argon (High)" {
		t.Errorf("the registered model has no name the person can read: %+v", stub.registered[0])
	}
	if m.Models.Chosen["orchestrator"] != "gemini-4-argon-high" {
		t.Fatalf("the chosen model is %q", m.Models.Chosen["orchestrator"])
	}
}

// TestTheOriginAfterAReloadSaysTheCatalog proves that the origin on screen
// always describes the list on screen.
//
// A reload of the catalog replaces the live list with the curated one: an
// origin that still names the API would be naming a list that is not there.
func TestTheOriginAfterAReloadSaysTheCatalog(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog(), lister: defaultLister()}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// The person opens the models and the source answers.
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)
	if !strings.Contains(flat(m.View()), "la fuente de la prueba") {
		t.Fatalf("the screen does not say where the list came from:\n%s", m.View())
	}

	// The catalog is reloaded, as it is when a credential is saved.
	up, _ := m.Update(modelsMsg{offers: checklistOffers(t, m)})
	m = up.(Model)

	view := flat(m.View())
	if strings.Contains(view, "la fuente de la prueba") {
		t.Fatalf("the screen still says the API answered a list it does not show:\n%s", m.View())
	}
	if !strings.Contains(view, "catálogo de pandorx") {
		t.Fatalf("the screen does not say the list is the catalog of pandorx:\n%s", m.View())
	}
}

// checklistOffers are the offers the screen had before the reload.
func checklistOffers(t *testing.T, m Model) []governance.AgentOffer {
	t.Helper()
	return m.Models.Offers
}

func TestModelsScreenToggleAllowModelOverride(t *testing.T) {
	stub := &checklistStub{available: checklistCatalog(), lister: defaultLister()}
	m := New(nil)
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	view := flat(m.View())
	if !strings.Contains(view, "MCP Model Override: [OFF]") {
		t.Fatalf("expected MCP Model Override [OFF], got:\n%s", m.View())
	}

	// Press 'o' to toggle
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	m = up.(Model)

	if !m.Models.AllowModelOverride {
		t.Fatalf("expected AllowModelOverride true after pressing 'o'")
	}
	viewAfter := flat(m.View())
	if !strings.Contains(viewAfter, "MCP Model Override: [ON]") {
		t.Fatalf("expected MCP Model Override [ON], got:\n%s", m.View())
	}
	if len(stub.written) == 0 || !stub.written[len(stub.written)-1].AllowModelOverride {
		t.Fatalf("expected stub.written to have AllowModelOverride=true")
	}

	// Press 'o' again to toggle back
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'o'}})
	m = up.(Model)
	if m.Models.AllowModelOverride {
		t.Fatalf("expected AllowModelOverride false after second 'o'")
	}
}

func TestModelsScreenScrollsLongModelListsWithoutOverflowing(t *testing.T) {
	var catalog []governance.ModelCatalogEntry
	var offers []governance.ModelOffer
	for i := 1; i <= 25; i++ {
		id := fmt.Sprintf("junie/model-%02d", i)
		catalog = append(catalog, governance.ModelCatalogEntry{
			ID:       id,
			Provider: governance.ProviderJunie,
			Agent:    governance.AgentJunie,
		})
		offers = append(offers, governance.ModelOffer{ID: id})
	}

	stub := &checklistStub{
		available: catalog,
		lister: &checklistLister{
			source: governance.ModelSource{ID: "junie", Label: "el CLI de Junie", Live: true},
			models: map[string][]governance.ModelOffer{governance.AgentJunie: offers},
		},
	}
	m := New(nil)
	m.Height = 25 // visibleRows = 10
	m.Config = stub
	m.ModelLister = stub
	m.Screen = ScreenModels
	m = modelsLoaded(t, m)

	// Roles -> Agents -> Models
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsKey(t, m, tea.KeyEnter)
	m = modelsAnswered(t, m)

	initial := flat(m.View())
	if !strings.Contains(initial, "junie/model-01") {
		t.Fatalf("expected first model in initial viewport:\n%s", m.View())
	}
	if strings.Contains(initial, "junie/model-25") {
		t.Fatalf("model-25 must not overflow into initial viewport:\n%s", m.View())
	}
	if !strings.Contains(initial, "↓ 15 más abajo") || !strings.Contains(initial, "1/25 modelos") {
		t.Fatalf("expected bottom scroll indicator and counter in initial view:\n%s", m.View())
	}

	// Walk cursor down to the last model; viewport must scroll with it.
	for i := 0; i < 24; i++ {
		m = modelsKey(t, m, tea.KeyDown)
	}
	scrolled := flat(m.View())
	if strings.Contains(scrolled, "junie/model-01") {
		t.Fatalf("model-01 should have scrolled out of viewport:\n%s", m.View())
	}
	if !strings.Contains(scrolled, "junie/model-25") {
		t.Fatalf("expected model-25 in scrolled viewport:\n%s", m.View())
	}
	if !strings.Contains(scrolled, "↑ 15 más arriba") || !strings.Contains(scrolled, "25/25 modelos") {
		t.Fatalf("expected top scroll indicator and 25/25 counter in scrolled view:\n%s", m.View())
	}
}
