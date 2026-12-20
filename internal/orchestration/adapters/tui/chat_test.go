package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// pReports records the artifacts the chat writes.
type pReports struct {
	saved []orchdomain.Artifact
	err   error
}

type testRequirementRunner struct {
	requests []RequirementRequest
	scopes   []PendingScope
	result   RequirementResult
	pending  *PendingPlan
	// pendingFor, when set, answers a pending plan only to that conversation.
	pendingFor string
	err        error
}

func (r *testRequirementRunner) RunRequirement(_ context.Context, request RequirementRequest) (RequirementResult, error) {
	r.requests = append(r.requests, request)
	return r.result, r.err
}

func (r *testRequirementRunner) PendingCheckpoint(_ context.Context, scope PendingScope) (*PendingPlan, error) {
	r.scopes = append(r.scopes, scope)
	if r.pendingFor != "" && scope.ChatSessionID != r.pendingFor {
		return nil, r.err
	}
	return r.pending, r.err
}

func (r *pReports) Save(_ context.Context, a orchdomain.Artifact) (string, error) {
	if r.err != nil {
		return "", r.err
	}
	r.saved = append(r.saved, a)
	return "pdd/req-01-endpoint-de-ping/plan.md", nil
}

// chatWithMessages returns a chat screen holding n user messages, with the
// terminal size the layout has to fit in.
func chatWithMessages(t *testing.T, n, width, height int) Model {
	t.Helper()
	previous := viewWidth
	viewWidth = width
	t.Cleanup(func() { viewWidth = previous })
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Width = width
	m.Height = height
	for i := 0; i < n; i++ {
		m.Chat.Messages = append(m.Chat.Messages, ChatMessage{
			Role:    "user",
			Content: fmt.Sprintf("mensaje-%02d", i),
		})
	}
	return m
}

func TestChatScrollUpAfterResponseShowsEarlierMessages(t *testing.T) {
	m := chatWithMessages(t, 40, 120, 40)

	// The orchestrator answers: the conversation is pinned to the last
	// message.
	up, _ := m.Update(conversationalResponseMsg{Response: "respuesta final"})
	m = up.(Model)

	if !strings.Contains(m.View(), "respuesta final") {
		t.Fatal("the answer is not visible: the viewport does not show the last message")
	}

	// The person scrolls up.
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = up.(Model)

	if strings.Contains(m.View(), "respuesta final") {
		t.Fatal("scroll up did not move the viewport: the last message is still visible")
	}
}

func TestChatScrollIsBoundedAtBothEnds(t *testing.T) {
	m := chatWithMessages(t, 40, 120, 40)

	up, _ := m.Update(conversationalResponseMsg{Response: "respuesta final"})
	m = up.(Model)

	// Up many times: the viewport stops at the first message and does not
	// go past it.
	for i := 0; i < 50; i++ {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
		m = up.(Model)
	}
	if !strings.Contains(m.View(), "mensaje-00") {
		t.Fatal("scrolling up did not reach the first message")
	}

	// Down many times: the viewport stops at the last message.
	for i := 0; i < 50; i++ {
		up, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
		m = up.(Model)
	}
	if !strings.Contains(m.View(), "respuesta final") {
		t.Fatal("scrolling down did not reach the last message")
	}
}

func TestChatFormalFlowWritesThePlanArtifact(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"minimax"}
	reports := &pReports{}
	m.Reports = reports

	m.Chat.Input.SetValue("REQ-01: endpoint de ping")
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	up, _ = m.Update(flowCompletedMsg{
		Summary:  "contratos OpenAPI generados",
		Provider: "minimax",
		Model:    "MiniMax-Text-01",
		TokensIn: 120,
		Task:     "REQ-01: endpoint de ping",
	})
	m = up.(Model)

	if len(reports.saved) != 1 {
		t.Fatalf("the chat wrote %d artifacts, want 1", len(reports.saved))
	}
	artifact := reports.saved[0]
	if artifact.Stage != orchdomain.ArtifactStagePlan {
		t.Errorf("the artifact stage is %q, want %q", artifact.Stage, orchdomain.ArtifactStagePlan)
	}
	if artifact.WorkItem != "REQ-01: endpoint de ping" {
		t.Errorf("the artifact work item is %q, want the task", artifact.WorkItem)
	}
	if artifact.Body != "contratos OpenAPI generados" {
		t.Errorf("the artifact body is %q, want the summary of the run", artifact.Body)
	}
	if !strings.Contains(m.Chat.StatusMsg, "pdd/req-01-endpoint-de-ping/plan.md") {
		t.Errorf("the status line does not name the artifact: %q", m.Chat.StatusMsg)
	}
}

func TestChatConversationalAnswerWritesNoArtifact(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat
	reports := &pReports{}
	m.Reports = reports

	m.Chat.Input.SetValue("hola")
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	up, _ = m.Update(conversationalResponseMsg{Response: "hola, ¿qué hacemos?"})
	m = up.(Model)

	if len(reports.saved) != 0 {
		t.Fatalf("the conversation wrote %d artifacts, want 0: exploring is not work", len(reports.saved))
	}
}

func TestChatViewFitsTerminalHeight(t *testing.T) {
	for _, height := range []int{24, 30, 40} {
		m := chatWithMessages(t, 30, 120, height)
		m.Chat.Steps[0].Status = "running"
		m.Chat.Steps[0].Details = "Diseñando contratos OpenAPI 3.1..."

		rows := lipgloss.Height(m.View())
		if rows > height {
			t.Errorf("the chat view is %d rows tall and the terminal has %d: the bottom is cut off", rows, height)
		}
	}
}

func TestChatScreenInitializationAndNavigation(t *testing.T) {
	m := New(&pDetector{})

	// Move cursor to menuChat (index 6)
	m.Menu.Picker.Cursor = menuChat
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if m.Screen != ScreenChat {
		t.Fatalf("enter on menuChat moved to %q, want %q", m.Screen, ScreenChat)
	}
	if cmd == nil {
		t.Fatal("chat screen initialization did not focus the textinput")
	}

	// Esc returns to ScreenMenu
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = up.(Model)
	if m.Screen != ScreenMenu {
		t.Fatalf("esc from chat moved to %q, want %q", m.Screen, ScreenMenu)
	}
}

func TestChatQuickCommands(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat

	// 1. Test !clear command
	m.Chat.Messages = []ChatMessage{{Role: "user", Content: "mensaje previo"}}
	m.Chat.Input.SetValue("!clear")
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if len(m.Chat.Messages) != 0 {
		t.Errorf("!clear did not clear messages: got %d", len(m.Chat.Messages))
	}

	// 2. Test /modelos jump
	m.Chat.Input.SetValue("/modelos")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenModels {
		t.Errorf("/modelos did not navigate to ScreenModels: got %q", m.Screen)
	}
	if cmd == nil {
		t.Error("/modelos did not trigger modelsCmd")
	}

	// 3. Test /mcp jump
	m.Screen = ScreenChat
	m.Chat.Input.SetValue("/mcp")
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenMCPServers {
		t.Errorf("/mcp did not navigate to ScreenMCPServers: got %q", m.Screen)
	}
	if cmd == nil {
		t.Error("/mcp did not trigger mcpServersCmd")
	}
}

func TestChatConversationalPromptDoesNotTriggerFlow(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat

	// Write greeting
	m.Chat.Input.SetValue("hola")

	// Press Enter
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	// In conversational chat, Running is true while the LLM completes, but steps are not running
	if m.Chat.Steps[0].Status == "running" {
		t.Fatal("greeting triggered flow steps when it should be conversational")
	}
	if cmd == nil {
		t.Fatal("conversational prompt should emit chat command")
	}
}

func TestChatRequirementWithCredentialsExecutesFlow(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude", "gemini"}
	m.Requirements = &testRequirementRunner{result: RequirementResult{
		LineageID: "lineage-1", State: "awaiting_plan_approval", Plan: "reviewable plan",
		PlanRevision: 1, AwaitingPlanApproval: true,
	}}

	// Write task into input
	taskText := "REQ-01: Generar endpoint POST /categories"
	m.Chat.Input.SetValue(taskText)

	// Press Enter
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if !m.Chat.Running {
		t.Fatal("submitting task with credentials did not mark chat as running")
	}
	if len(m.Chat.Messages) != 1 || m.Chat.Messages[0].Content != taskText {
		t.Fatalf("user message was not recorded correctly: %+v", m.Chat.Messages)
	}
	if cmd == nil {
		t.Fatal("submitting task did not trigger flow execution command")
	}

	// Step update
	up, _ = m.Update(stepProgressMsg{
		StepIndex: 0,
		Status:    "completed",
		Details:   "OpenAPI spec generated",
	})
	m = up.(Model)
	if m.Chat.Steps[0].Status != "completed" {
		t.Fatalf("step 0 status is %q, want completed", m.Chat.Steps[0].Status)
	}
	if m.Chat.Steps[1].Status != "running" {
		t.Fatalf("step 1 status is %q, want running", m.Chat.Steps[1].Status)
	}

	// Flow completion
	up, _ = m.Update(cmd().(flowCompletedMsg))
	m = up.(Model)

	if m.Chat.Running {
		t.Fatal("chat is still running after flow completion")
	}
	if len(m.Chat.Messages) != 2 || m.Chat.Messages[1].Role != "assistant" {
		t.Fatalf("assistant summary message was not added: %+v", m.Chat.Messages)
	}

	// Verify rendering output contains conversation and steps in two columns
	view := m.View()
	if !strings.Contains(view, taskText) {
		t.Errorf("view does not contain task text: %s", view)
	}
	if !strings.Contains(view, "Monitor de Ejecución") {
		t.Errorf("view does not show execution monitor header: %s", view)
	}
	// The flow stopped at the human gate: the orchestrator wrote the plan and
	// now waits for a decision, so its row is not "HECHO".
	if !strings.Contains(view, "[…] Orquestador") {
		t.Errorf("view does not show the orchestrator waiting: %s", view)
	}
	if m.Chat.PendingPlan == nil || m.Chat.PendingPlan.LineageID != "lineage-1" || m.Chat.PendingPlan.Revision != 1 {
		t.Fatalf("pending plan checkpoint was not captured: %#v", m.Chat.PendingPlan)
	}
}

func TestPlanActionUsesPersistedLineageAndRevision(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{
		LineageID: "lineage-7", State: "awaiting_plan_approval", Plan: "revised plan",
		PlanRevision: 2, AwaitingPlanApproval: true,
	}}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Requirements = runner
	m.Chat.CurrentTask = "REQ-7 task"
	m.Chat.PendingPlan = &PendingPlan{LineageID: "lineage-7", Revision: 1, Task: "REQ-7 task"}
	m.Chat.Input.SetValue("/planner changes include rollback")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil || !m.Chat.Running {
		t.Fatal("plan change action did not dispatch")
	}
	result := cmd()
	msg, ok := result.(flowCompletedMsg)
	if !ok {
		t.Fatalf("plan decision returned %T", result)
	}
	if len(runner.requests) != 1 {
		t.Fatalf("runner received %d requests", len(runner.requests))
	}
	request := runner.requests[0]
	if request.PlanDecision != "request_changes" || request.PlanRevision != 1 || request.LineageID != "lineage-7" || request.PlanFeedback != "include rollback" {
		t.Fatalf("request = %#v", request)
	}
	updated, _ = m.Update(msg)
	m = updated.(Model)
	if m.Chat.PendingPlan == nil || m.Chat.PendingPlan.Revision != 2 {
		t.Fatalf("new revision was not installed: %#v", m.Chat.PendingPlan)
	}
}

func TestPlanApprovalActionPassesCurrentCheckpoint(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{LineageID: "lineage-9", State: "approved", Summary: "flow complete"}}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Requirements = runner
	m.Chat.CurrentTask = "REQ-9 task"
	m.Chat.PendingPlan = &PendingPlan{LineageID: "lineage-9", Revision: 3, Task: "REQ-9 task"}
	m.Chat.Input.SetValue("/planner approve")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("approval did not dispatch")
	}
	result := cmd()
	if len(runner.requests) != 1 || runner.requests[0].PlanDecision != "approve" || runner.requests[0].PlanRevision != 3 || runner.requests[0].LineageID != "lineage-9" {
		t.Fatalf("approval request = %+v", runner.requests)
	}
	updated, _ = m.Update(result)
	m = updated.(Model)
	if m.Chat.PendingPlan != nil || m.Chat.Running {
		t.Fatalf("completed approval left pending state: %#v, running=%t", m.Chat.PendingPlan, m.Chat.Running)
	}
}

// TestChatRetiredPlanCommandDoesNotStartTheFormalFlow pins that /plan is
// gone: it was the name of a phase, and the phase is not something the
// person types. The chat says where it went instead of running it.
func TestChatRetiredPlanCommandDoesNotStartTheFormalFlow(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{
		LineageID: "lineage-3", State: "awaiting_plan_approval", Plan: "el plan del planner",
		PlanRevision: 1, AwaitingPlanApproval: true,
	}}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner

	m.Chat.Input.SetValue("/plan arreglar el scroll de pandorx")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("/plan <tarea> started something: the phase is not a command")
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want 0", len(runner.requests))
	}
	if !strings.Contains(m.Chat.StatusMsg, "/planner") {
		t.Errorf("the chat did not say where the command went: %q", m.Chat.StatusMsg)
	}
}

// TestChatExecuteShortcutDoesNotStartTheFormalFlow pins the other half of the
// decision: the phase shortcut is gone too.
func TestChatExecuteShortcutDoesNotStartTheFormalFlow(t *testing.T) {
	runner := &testRequirementRunner{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner

	m.Chat.Input.SetValue("/ejecutar endpoint de ping")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		cmd()
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want 0: the phase shortcut is gone", len(runner.requests))
	}
}

// TestChatRequirementStillStartsTheFormalFlow pins what the human writes
// now: the requirement identifier.
func TestChatRequirementStillStartsTheFormalFlow(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{
		LineageID: "lineage-4", State: "awaiting_plan_approval", Plan: "el plan",
		PlanRevision: 1, AwaitingPlanApproval: true,
	}}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner

	m.Chat.Input.SetValue("REQ-01: endpoint de ping")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd == nil {
		t.Fatal("REQ-XX did not start the formal flow")
	}
	cmd()
	if len(runner.requests) != 1 {
		t.Fatalf("the runner received %d requests, want 1", len(runner.requests))
	}
	if runner.requests[0].Task != "REQ-01: endpoint de ping" {
		t.Errorf("the task is %q, want the requirement", runner.requests[0].Task)
	}
}

// TestTheChatStartsWhenNoRoleNeedsACredential proves that a machine whose
// roles all run on a runtime that carries its own session starts the formal
// flow.
//
// Antigravity and Codex ask for no key: a machine with only Antigravity has
// everything the flow needs, and a gate that asks for a credential there
// stops a flow that could run.
func TestTheChatStartsWhenNoRoleNeedsACredential(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{LineageID: "lineage-1", State: "approved"}}
	stub := &checklistStub{
		available: []governance.ModelCatalogEntry{
			{ID: "gemini-4-argon-high", Provider: governance.ProviderAntigravity, Agent: governance.AgentAntigravity},
		},
		configured: governance.RoleAssignments{
			OrchestratorModel: "gemini-4-argon-high",
			PlannerModel:      "gemini-4-argon-high",
			ImplementerModel:  "gemini-4-argon-high",
			ReviewerModel:     "gemini-4-argon-high",
		},
	}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Config = stub
	m.Requirements = runner

	m.Chat.Input.SetValue("REQ-01: endpoint de ping")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd == nil {
		t.Fatalf("the flow did not start without a credential it does not need: %s", m.Chat.StatusMsg)
	}
	cmd()
	if len(runner.requests) != 1 {
		t.Fatalf("the runner received %d requests, want 1", len(runner.requests))
	}
}

// TestTheChatSaysWhichApiKeyIsMissing proves that the gate names the
// provider whose key is missing, and how to enter it.
//
// A message that says "no credentials" without saying which one leaves the
// person guessing. The key that pays for the tokens is named, and the
// command that stores it is named too.
func TestTheChatSaysWhichApiKeyIsMissing(t *testing.T) {
	runner := &testRequirementRunner{}
	stub := &checklistStub{
		available: []governance.ModelCatalogEntry{
			{ID: "claude-opus-4-8", Provider: governance.ProviderClaude, Agent: governance.AgentClaude},
			{ID: "gemini-4-argon-high", Provider: governance.ProviderAntigravity, Agent: governance.AgentAntigravity},
		},
		configured: governance.RoleAssignments{
			OrchestratorModel: "claude-opus-4-8",
			PlannerModel:      "claude-opus-4-8",
			ImplementerModel:  "gemini-4-argon-high",
			ReviewerModel:     "gemini-4-argon-high",
		},
	}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Config = stub
	m.Requirements = runner

	m.Chat.Input.SetValue("REQ-01: endpoint de ping")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("the flow started without the credential it needs")
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want 0", len(runner.requests))
	}
	said := ""
	for _, message := range m.Chat.Messages {
		said += message.Content + "\n"
	}
	if !strings.Contains(said, "claude-opus-4-8") {
		t.Errorf("the chat does not name the model of the blocked role: %q", said)
	}
	if !strings.Contains(said, "no hay API key de claude") {
		t.Errorf("the chat does not name the key that is missing: %q", said)
	}
	if !strings.Contains(said, "pandorx config set-key claude") {
		t.Errorf("the chat does not say how to enter the key: %q", said)
	}
}

// TestTheChatSaysWhichRoleHasAnUnknownModel proves that a role pointing at an
// id the catalog does not know is said, with the role and the id.
//
// The runtime is deduced from the catalog: an id nobody knows is a role that
// cannot run, and the person has to choose another model for it.
func TestTheChatSaysWhichRoleHasAnUnknownModel(t *testing.T) {
	runner := &testRequirementRunner{}
	stub := &checklistStub{
		available: []governance.ModelCatalogEntry{
			{ID: "gemini-4-argon-high", Provider: governance.ProviderAntigravity, Agent: governance.AgentAntigravity},
		},
		configured: governance.RoleAssignments{
			OrchestratorModel: "gemini-4-argon-high",
			PlannerModel:      "gemini-4-argon-high",
			ImplementerModel:  "claude-opus-5-5-low",
			ReviewerModel:     "gemini-4-argon-high",
		},
	}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Config = stub
	m.Requirements = runner

	m.Chat.Input.SetValue("REQ-01: endpoint de ping")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("the flow started with a role that cannot resolve")
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want 0", len(runner.requests))
	}
	said := ""
	for _, message := range m.Chat.Messages {
		said += message.Content + "\n"
	}
	if !strings.Contains(said, "implementer") {
		t.Errorf("the chat does not name the blocked role: %q", said)
	}
	if !strings.Contains(said, "claude-opus-5-5-low") {
		t.Errorf("the chat does not name the model that does not exist: %q", said)
	}
}

// TestTheChatSaysThatARuntimeWithoutAnAdapterCannotRun proves that the gate
// does not send the person after a credential that would not help.
//
// A runtime without an adapter cannot run, with a key or without one. Asking
// for the key first would send her to store a secret that changes nothing.
func TestTheChatSaysThatARuntimeWithoutAnAdapterCannotRun(t *testing.T) {
	runner := &testRequirementRunner{}
	stub := &checklistStub{
		available: []governance.ModelCatalogEntry{
			{ID: "gpt-4o", Provider: governance.ProviderOpenAI, Agent: "openai"},
			{ID: "gemini-4-argon-high", Provider: governance.ProviderAntigravity, Agent: governance.AgentAntigravity},
		},
		configured: governance.RoleAssignments{
			OrchestratorModel: "gemini-4-argon-high",
			PlannerModel:      "gemini-4-argon-high",
			ImplementerModel:  "gpt-4o",
			ReviewerModel:     "gemini-4-argon-high",
		},
	}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Config = stub
	m.Requirements = runner

	m.Chat.Input.SetValue("REQ-01: endpoint de ping")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("the flow started with a runtime that cannot run")
	}
	said := ""
	for _, message := range m.Chat.Messages {
		said += message.Content + "\n"
	}
	if !strings.Contains(said, "implementer") {
		t.Errorf("the chat does not name the blocked role: %q", said)
	}
	if !strings.Contains(said, "adapter") {
		t.Errorf("the chat does not say that the runtime cannot run: %q", said)
	}
	if strings.Contains(said, "config set-key") {
		t.Errorf("the chat asks for a credential that would not help: %q", said)
	}
}

func TestChatPlannerVerbsDecideThePendingPlan(t *testing.T) {
	for _, tc := range []struct {
		input    string
		decision string
		feedback string
	}{
		{input: "/planner approve", decision: "approve"},
		{input: "/planner reject", decision: "reject"},
		{input: "/planner changes agrega rollback", decision: "request_changes", feedback: "agrega rollback"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			runner := &testRequirementRunner{result: RequirementResult{
				LineageID: "lineage-5", State: "approved", Summary: "flow complete",
			}}
			m := New(&pDetector{})
			m.Screen = ScreenChat
			m.Requirements = runner
			m.Chat.CurrentTask = "REQ-5 task"
			m.Chat.PendingPlan = &PendingPlan{LineageID: "lineage-5", Revision: 1, Task: "REQ-5 task"}
			m.Chat.Input.SetValue(tc.input)

			up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m = up.(Model)
			if cmd == nil {
				t.Fatalf("%s did not dispatch a decision", tc.input)
			}
			cmd()
			if len(runner.requests) != 1 {
				t.Fatalf("the runner received %d requests, want 1", len(runner.requests))
			}
			request := runner.requests[0]
			if request.PlanDecision != tc.decision {
				t.Errorf("the decision is %q, want %q", request.PlanDecision, tc.decision)
			}
			if request.PlanFeedback != tc.feedback {
				t.Errorf("the feedback is %q, want %q", request.PlanFeedback, tc.feedback)
			}
			if request.LineageID != "lineage-5" || request.PlanRevision != 1 {
				t.Errorf("the decision is not bound to the pending plan: %+v", request)
			}
			if request.Task != "REQ-5 task" {
				t.Errorf("the decision changed the task: %q", request.Task)
			}
		})
	}
}

func TestChatPlannerWithoutTaskDoesNotStartAFlow(t *testing.T) {
	runner := &testRequirementRunner{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner

	m.Chat.Input.SetValue("/planner")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("/planner without a task started a flow")
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want 0", len(runner.requests))
	}
	if !strings.Contains(m.Chat.StatusMsg, "/planner <tarea>") {
		t.Errorf("the status line is %q, want the usage of the planner command", m.Chat.StatusMsg)
	}
}

// TestChatPlannerPrefixNeedsAWordBoundary pins that the command is a word
// and not a prefix: "/planner" is the planner and "/planning" is nothing.
func TestChatPlannerPrefixNeedsAWordBoundary(t *testing.T) {
	runner := &testRequirementRunner{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner

	// "/planning" is not the "/planner" command.
	m.Chat.Input.SetValue("/planning el scroll")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd == nil {
		t.Fatal("/planning did not answer")
	}
	result := cmd()
	if _, ok := result.(conversationalResponseMsg); !ok {
		t.Fatalf("/planning started a formal flow: %T", result)
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want 0", len(runner.requests))
	}
}

// TestChatPlannerStartsTheFormalFlow pins that asking the planner for a
// plan runs the flow until its first gate: the plan waits for the human.
func TestChatPlannerStartsTheFormalFlow(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{
		LineageID: "lineage-7", State: "awaiting_plan_approval", Plan: "el plan del planner",
		PlanRevision: 1, AwaitingPlanApproval: true,
	}}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner

	m.Chat.Input.SetValue("/planner arreglar el scroll de pandorx")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd == nil {
		t.Fatal("/planner <tarea> did not start the formal flow")
	}
	cmd()
	if len(runner.requests) != 1 {
		t.Fatalf("the runner received %d requests, want 1", len(runner.requests))
	}
	request := runner.requests[0]
	if request.Task != "arreglar el scroll de pandorx" {
		t.Errorf("the task is %q, want the text after the command", request.Task)
	}
	if request.PlanDecision != "" {
		t.Errorf("the request carries a decision %q, want none: the plan has to be written first", request.PlanDecision)
	}
}

// TestChatPlannerRefusesATaskWhileAPlanWaits pins that a plan that waits is
// decided first: two plans in the air are two plans nobody decided.
func TestChatPlannerRefusesATaskWhileAPlanWaits(t *testing.T) {
	runner := &testRequirementRunner{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner
	m.Chat.PendingPlan = &PendingPlan{LineageID: "lineage-8", Revision: 1, Task: "REQ-8 task"}

	m.Chat.Input.SetValue("/planner otra cosa")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("/planner <tarea> started a flow while a plan was waiting")
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want 0", len(runner.requests))
	}
	if !strings.Contains(m.Chat.StatusMsg, "pendiente de decisión") {
		t.Errorf("the status line is %q, want the pending-plan message", m.Chat.StatusMsg)
	}
}

// fakeOrchestrator records what the chat asked and answers what the test
// wants.
type fakeOrchestrator struct {
	requests []run_flow.ProviderRequest
	turn     OrchestratorTurn
	err      error
}

func (o *fakeOrchestrator) Complete(_ context.Context, req run_flow.ProviderRequest) (OrchestratorTurn, error) {
	o.requests = append(o.requests, req)
	if o.err != nil {
		return OrchestratorTurn{}, o.err
	}
	return o.turn, nil
}

// fakeConversations records what the chat persisted.
type fakeConversations struct {
	sessionID       string
	providerSession string
	messages        []ChatMessage
	stored          []ChatMessage
	provenances     []TurnProvenance
	// sessions maps a task id to the conversation id of that task. A scope
	// that is not listed resolves to sessionID, the general thread.
	sessions map[string]string
	// scopes lists the task conversations the store knows.
	scopes []StoredConversation
	// asked records every scope the chat resolved, in order.
	asked []ConversationScope
	// savedTo and readFrom record the conversation of each store call.
	savedTo  []string
	readFrom []string
	// saveErr, when set, fails every store write.
	saveErr error
	// providerSessionValue is the typed identity stored after adoption.
	providerSessionValue *orchdomain.ProviderSession
	// closed records the tombstones of retired sessions, in order.
	closed []orchdomain.ProviderSessionTombstone
}

func (c *fakeConversations) SessionID(_ context.Context, scope ConversationScope) (string, error) {
	c.asked = append(c.asked, scope)
	if id, ok := c.sessions[scope.TaskID]; ok {
		return id, nil
	}
	return c.sessionID, nil
}

func (c *fakeConversations) Scopes(_ context.Context) ([]StoredConversation, error) {
	return c.scopes, nil
}

func (c *fakeConversations) ProviderSession(_ context.Context, _ string) (*orchdomain.ProviderSession, error) {
	if c.providerSessionValue != nil {
		return c.providerSessionValue, nil
	}
	if c.providerSession == "" {
		return nil, nil
	}
	return &orchdomain.ProviderSession{ID: c.providerSession}, nil
}

func (c *fakeConversations) SetProviderSession(_ context.Context, _ string, session *orchdomain.ProviderSession) error {
	c.providerSessionValue = session
	c.providerSession = ""
	if session != nil {
		c.providerSession = session.ID
	}
	return nil
}

func (c *fakeConversations) CloseProviderSession(_ context.Context, sessionID string, cause orchdomain.SessionCloseCause) error {
	id := c.providerSession
	if c.providerSessionValue != nil {
		id = c.providerSessionValue.ID
	}
	if id != "" {
		owner := orchdomain.SessionOwner{Kind: orchdomain.SessionOwnerChat, ID: sessionID}
		c.closed, _ = orchdomain.AppendProviderSessionTombstone(c.closed,
			orchdomain.NewProviderSessionTombstone(owner, id, c.providerSessionValue, cause, time.Now().UTC()))
	}
	c.providerSession, c.providerSessionValue = "", nil
	return nil
}

func (c *fakeConversations) SaveMessage(_ context.Context, sessionID string, msg ChatMessage, turn TurnProvenance) error {
	if c.saveErr != nil {
		return c.saveErr
	}
	c.savedTo = append(c.savedTo, sessionID)
	c.messages = append(c.messages, msg)
	c.provenances = append(c.provenances, turn)
	return nil
}

func (c *fakeConversations) Messages(_ context.Context, sessionID string) ([]ChatMessage, error) {
	c.readFrom = append(c.readFrom, sessionID)
	return c.stored, nil
}

// chatWithOrchestrator returns a chat screen that answers through the given
// orchestrator.
func chatWithOrchestrator(t *testing.T, orchestrator Orchestrator, conversations Conversations) Model {
	t.Helper()
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Orchestrator = orchestrator
	m.Conversations = conversations
	return m
}

func TestConversationalTurnAsksTheOrchestratorWithTheHistoryAndTheSession(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "respuesta", SessionID: "sesion-1"},
	}}
	m := chatWithOrchestrator(t, orchestrator, nil)
	m.Chat.Messages = append(m.Chat.Messages,
		ChatMessage{Role: "user", Content: "hola"},
		ChatMessage{Role: "assistant", Content: "buenas"},
	)

	m.Chat.Input.SetValue("revisemos la documentación")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the conversational turn did not dispatch")
	}
	if _, ok := cmd().(conversationalResponseMsg); !ok {
		t.Fatal("the conversational turn did not answer")
	}

	if len(orchestrator.requests) != 1 {
		t.Fatalf("the orchestrator received %d requests, want 1", len(orchestrator.requests))
	}
	request := orchestrator.requests[0]
	if !strings.Contains(request.Prompt, "revisemos la documentación") {
		t.Errorf("the prompt does not carry the message: %q", request.Prompt)
	}
	if len(request.History) != 2 {
		t.Fatalf("the history carries %d turns, want the 2 prior ones", len(request.History))
	}
	if request.History[0].Role != "user" || request.History[1].Role != "assistant" {
		t.Errorf("the history lost the roles: %+v", request.History)
	}
	if strings.Contains(request.Prompt, "revisemos la documentación") && len(request.History) != 2 {
		t.Error("the message of the turn must not be part of its own history")
	}
}

func TestConversationalTurnKeepsOneSessionAcrossTurns(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "primera", SessionID: "sesion-1"},
	}}
	m := chatWithOrchestrator(t, orchestrator, nil)

	m.Chat.Input.SetValue("hola")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)
	if m.Chat.ProviderSessionID != "sesion-1" {
		t.Fatalf("the session is %q, want the one the provider opened", m.Chat.ProviderSessionID)
	}

	// The second turn continues the same session.
	orchestrator.turn = OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "segunda", SessionID: "sesion-1", SessionResumed: true},
	}
	m.Chat.Input.SetValue("otra cosa")
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)

	if len(orchestrator.requests) != 2 {
		t.Fatalf("the orchestrator received %d requests, want 2", len(orchestrator.requests))
	}
	if orchestrator.requests[1].SessionID != "sesion-1" {
		t.Errorf("the second turn carried the session %q, want sesion-1", orchestrator.requests[1].SessionID)
	}
	if !m.Chat.LastTurn.SessionResumed {
		t.Error("the chat does not know that the session was continued")
	}
}

// TestLegacyChatSessionIsAdoptedOnce pins that a legacy handle is sealed once
// with the owner, provider and model of the successful turn, that resuming
// never rewrites it, and that a failing turn adopts nothing (ADR 0048 D2-D3).
func TestLegacyChatSessionIsAdoptedOnce(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "hola", SessionID: "sesion-1", SessionResumed: true},
	}}
	conversations := &fakeConversations{sessionID: "chat-1", providerSession: "sesion-1"}
	m := chatWithOrchestrator(t, orchestrator, conversations)
	turn := func() {
		m.Chat.Input.SetValue("hola")
		up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = up.(Model)
		up, _ = m.Update(cmd().(conversationalResponseMsg))
		m = up.(Model)
	}
	turn()
	adopted := conversations.providerSessionValue
	owner := orchdomain.SessionOwner{Kind: orchdomain.SessionOwnerChat, ID: "chat-1"}
	if adopted == nil || !adopted.OwnedBy(owner) || adopted.Provider != "claude" || adopted.Model != "opus" {
		t.Fatalf("adopted = %+v, want the turn's owner, provider and model", adopted)
	}
	turn()
	if conversations.providerSessionValue != adopted {
		t.Error("a resumed turn rewrote the adopted identity")
	}

	conversations = &fakeConversations{sessionID: "chat-1", providerSession: "legacy-1"}
	orchestrator.err = errors.New("provider down")
	m = chatWithOrchestrator(t, orchestrator, conversations)
	turn()
	if conversations.providerSessionValue != nil {
		t.Fatalf("a failed turn adopted %+v", conversations.providerSessionValue)
	}
}

// TestProviderWithoutSessionClearsTheStoredOne pins that a provider that
// stops answering with a session does not leave a stale one behind: the next
// turn would send it again, and the provider would reject it again.
func TestProviderWithoutSessionClearsTheStoredOne(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "minimax", Model: "MiniMax-Text-01",
		Response: run_flow.ProviderResponse{Output: "hola"},
	}}
	conversations := &fakeConversations{sessionID: "chat-1", providerSession: "sesion-vieja"}
	m := chatWithOrchestrator(t, orchestrator, conversations)

	m.Chat.Input.SetValue("hola")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)

	if conversations.providerSession != "" {
		t.Errorf("the stored session is %q, want it cleared", conversations.providerSession)
	}
	if m.Chat.ProviderSessionID != "" {
		t.Errorf("the session is %q, want none", m.Chat.ProviderSessionID)
	}
}

func TestConversationalTurnReportsTheProvenance(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "minimax", Model: "MiniMax-Text-01",
		Response: run_flow.ProviderResponse{Output: "hola", TokensIn: 120, TokensOut: 45, CostUSD: 0.0021},
	}}
	m := chatWithOrchestrator(t, orchestrator, nil)

	m.Chat.Input.SetValue("hola")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)

	status := m.Chat.StatusMsg
	for _, want := range []string{"minimax", "MiniMax-Text-01", "120/45", "0.0021"} {
		if !strings.Contains(status, want) {
			t.Errorf("the status line %q does not carry %q", status, want)
		}
	}
	if !strings.Contains(status, "sin sesión") {
		t.Errorf("the status line %q does not say that the provider keeps no session", status)
	}
}

func TestConversationalTurnSaysWhenTheSessionIsAlive(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "hola", SessionID: "sesion-1", SessionResumed: true},
	}}
	m := chatWithOrchestrator(t, orchestrator, nil)

	m.Chat.Input.SetValue("hola")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)

	if !strings.Contains(m.Chat.StatusMsg, "sesión: viva") {
		t.Errorf("the status line %q does not say that the session is alive", m.Chat.StatusMsg)
	}
}

func TestConversationHistoryIsBoundedByTokens(t *testing.T) {
	m := chatWithOrchestrator(t, &fakeOrchestrator{}, nil)
	// Forty short turns do not hit the token bound: the old twenty-message
	// cut would have dropped half of them.
	for i := 0; i < 40; i++ {
		m.Chat.Messages = append(m.Chat.Messages, ChatMessage{Role: "user", Content: "mensaje"})
	}
	turns, truncated := m.conversationHistory()
	if len(turns) != 40 {
		t.Fatalf("the history carries %d turns, want all 40 short turns", len(turns))
	}
	if truncated {
		t.Error("the chat cut a history that fits the token budget")
	}

	// One huge turn exceeds the budget and the bound keeps the recent tail.
	m.Chat.Messages = append(m.Chat.Messages, ChatMessage{Role: "user", Content: strings.Repeat("palabra ", 20000)})
	turns, truncated = m.conversationHistory()
	if !truncated || !strings.Contains(turns[len(turns)-1].Content, "palabra") {
		t.Fatalf("the bound did not keep the recent tail: truncated=%v turns=%#v", truncated, turns)
	}
}

// TestConversationHistoryKeepsRoleAndFormal pins that the replay never
// rewrites a system turn as user and never loses the formal marker.
func TestConversationHistoryKeepsRoleAndFormal(t *testing.T) {
	m := chatWithOrchestrator(t, &fakeOrchestrator{}, nil)
	m.Chat.Messages = []ChatMessage{
		{ID: "m1", Role: "system", Content: "reglas"},
		{ID: "m2", Role: "user", Content: "requerimiento", Formal: true},
	}
	turns, _ := m.conversationHistory()
	if len(turns) != 2 {
		t.Fatalf("turns = %#v", turns)
	}
	if turns[0].Role != "system" || turns[0].ID != "m1" {
		t.Fatalf("the system turn became %#v", turns[0])
	}
	if !turns[1].Formal {
		t.Fatalf("the formal turn lost its marker: %#v", turns[1])
	}
}

// chatTurn runs one conversational turn through the update loop.
func chatTurn(t *testing.T, m Model, input string) Model {
	t.Helper()
	m.Chat.Input.SetValue(input)
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the conversational turn did not dispatch")
	}
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	return up.(Model)
}

// TestSessionFailureKeepsOrRetiresTheHandle pins ADR 0048 D7 in the chat: an
// expired session is retired instead of being sent again forever, and a
// transient failure (network, timeout) keeps a valid one.
func TestSessionFailureKeepsOrRetiresTheHandle(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		retire    bool
		wantCause orchdomain.SessionCloseCause
	}{
		{name: "expired", err: &orchdomain.SessionError{Kind: orchdomain.ErrSessionExpired, ID: "sesi…"}, retire: true, wantCause: orchdomain.SessionCloseExpired},
		{name: "transient", err: fmt.Errorf("claude: connection reset by peer")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
				Provider: "claude", Model: "opus",
				Response: run_flow.ProviderResponse{Output: "hola", SessionID: "sesion-1"},
			}}
			conversations := &fakeConversations{sessionID: "chat-1"}
			m := chatWithOrchestrator(t, orchestrator, conversations)
			m = chatTurn(t, m, "hola")

			orchestrator.err = test.err
			m = chatTurn(t, m, "otra cosa")

			want := "sesion-1"
			if test.retire {
				want = ""
			}
			if m.Chat.ProviderSessionID != want || conversations.providerSession != want {
				t.Errorf("session = (%q, stored %q), want %q", m.Chat.ProviderSessionID, conversations.providerSession, want)
			}
			if test.retire && !strings.Contains(m.Chat.StatusMsg, "ya no es válida") {
				t.Errorf("the status line %q does not tell the person that the session was retired", m.Chat.StatusMsg)
			}
			if test.retire {
				if len(conversations.closed) != 1 || conversations.closed[0].ID != "sesion-1" || conversations.closed[0].Cause != test.wantCause {
					t.Errorf("tombstones = %+v, want one for sesion-1 (%s)", conversations.closed, test.wantCause)
				}
			} else if len(conversations.closed) != 0 {
				t.Errorf("a transient failure closed the session: %+v", conversations.closed)
			}
		})
	}
}

// TestProviderAnswerWithAnotherSessionReplacesTheStoredOne pins ADR 0048 D5:
// a successful turn that answers with another id closes the previous handle
// before storing the new identity, so two never stay active for one owner.
func TestProviderAnswerWithAnotherSessionReplacesTheStoredOne(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "primera", SessionID: "sesion-1"},
	}}
	conversations := &fakeConversations{sessionID: "chat-1"}
	m := chatWithOrchestrator(t, orchestrator, conversations)
	m = chatTurn(t, m, "hola")

	orchestrator.turn = OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "segunda", SessionID: "sesion-2"},
	}
	m = chatTurn(t, m, "otra cosa")

	if m.Chat.ProviderSessionID != "sesion-2" || conversations.providerSession != "sesion-2" {
		t.Fatalf("session = (%q, stored %q), want the answered sesion-2", m.Chat.ProviderSessionID, conversations.providerSession)
	}
	if len(conversations.closed) != 1 || conversations.closed[0].ID != "sesion-1" || conversations.closed[0].Cause != orchdomain.SessionCloseReplaced {
		t.Fatalf("tombstones = %+v, want sesion-1 replaced", conversations.closed)
	}
}

// runBatch runs a bubbletea batch and returns the messages it produced.
func runBatch(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	result := cmd()
	batch, ok := result.(tea.BatchMsg)
	if !ok {
		return []tea.Msg{result}
	}
	var out []tea.Msg
	for _, inner := range batch {
		if inner == nil {
			continue
		}
		if msg := inner(); msg != nil {
			out = append(out, msg)
		}
	}
	return out
}

// TestChatLoadsThePersistedConversation pins that a reopened chat shows the
// thread it left: without it, the conversation starts from zero for the
// providers that keep no session of their own.
func TestChatLoadsThePersistedConversation(t *testing.T) {
	conversations := &fakeConversations{
		sessionID: "chat-1",
		stored: []ChatMessage{
			{Role: "user", Content: "hola"},
			{Role: "assistant", Content: "buenas"},
		},
	}
	m := chatWithOrchestrator(t, &fakeOrchestrator{}, conversations)

	// The chat opens from the menu, and that is when the conversation of
	// the workspace is read.
	m.Screen = ScreenMenu
	m.Menu.Picker.Cursor = menuChat
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if m.Screen != ScreenChat {
		t.Fatalf("the menu opened %q, want the chat", m.Screen)
	}
	if cmd == nil {
		t.Fatal("the chat did not ask for the persisted conversation")
	}
	for _, msg := range runBatch(cmd) {
		up, _ = m.Update(msg)
		m = up.(Model)
	}

	if len(m.Chat.Messages) != 2 {
		t.Fatalf("the chat shows %d messages, want the 2 it left", len(m.Chat.Messages))
	}
	if m.Chat.Messages[1].Content != "buenas" {
		t.Errorf("the chat shows %q, want the persisted answer", m.Chat.Messages[1].Content)
	}
}

// TestChatRecoversPendingPlanOnOpen proves that a reopened chat rehydrates
// an unapproved plan checkpoint (H-5).
func TestChatRecoversPendingPlanOnOpen(t *testing.T) {
	conversations := &fakeConversations{sessionID: "chat-1"}
	m := chatWithOrchestrator(t, &fakeOrchestrator{}, conversations)
	m.Requirements = &testRequirementRunner{
		pending: &PendingPlan{
			LineageID: "lineage-recovered",
			Revision:  2,
			Task:      "REQ-recovered: endpoint",
		},
	}
	m.Screen = ScreenMenu
	m.Menu.Picker.Cursor = menuChat
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	for _, msg := range runBatch(cmd) {
		up, _ = m.Update(msg)
		m = up.(Model)
	}

	if m.Chat.PendingPlan == nil {
		t.Fatal("pending plan was not recovered on open")
	}
	if m.Chat.PendingPlan.LineageID != "lineage-recovered" || m.Chat.PendingPlan.Revision != 2 {
		t.Fatalf("unexpected recovered plan: %#v", m.Chat.PendingPlan)
	}
	if m.Chat.Steps[0].Status != "awaiting" {
		t.Errorf("orchestrator step status = %q, want awaiting", m.Chat.Steps[0].Status)
	}
}

func TestPersistedSessionIsUsedWhenTheChatHasNone(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "hola", SessionID: "sesion-1"},
	}}
	conversations := &fakeConversations{sessionID: "chat-1", providerSession: "sesion-persistida"}
	m := chatWithOrchestrator(t, orchestrator, conversations)

	m.Chat.Input.SetValue("hola")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	cmd()

	if len(orchestrator.requests) != 1 {
		t.Fatalf("the orchestrator received %d requests, want 1", len(orchestrator.requests))
	}
	if orchestrator.requests[0].SessionID != "sesion-persistida" {
		t.Errorf("the turn carried the session %q, want the persisted one", orchestrator.requests[0].SessionID)
	}
}

func TestConversationIsPersistedWithItsProvenance(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "la respuesta", SessionID: "sesion-1", TokensIn: 10, TokensOut: 20},
	}}
	conversations := &fakeConversations{sessionID: "chat-1"}
	m := chatWithOrchestrator(t, orchestrator, conversations)

	m.Chat.Input.SetValue("hola")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)

	if len(conversations.messages) != 2 {
		t.Fatalf("the conversation stored %d messages, want the question and the answer", len(conversations.messages))
	}
	if conversations.messages[0].Role != "user" || conversations.messages[1].Role != "assistant" {
		t.Errorf("the stored messages lost their roles: %+v", conversations.messages)
	}
	if conversations.provenances[1].Provider != "claude" || conversations.provenances[1].TokensOut != 20 {
		t.Errorf("the answer was stored without its provenance: %+v", conversations.provenances[1])
	}
	if conversations.providerSession != "sesion-1" {
		t.Errorf("the session stored is %q, want sesion-1", conversations.providerSession)
	}
}

func TestCompletedFlowKeepsPlannerOutputInPlanArtifact(t *testing.T) {
	reports := &pReports{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Reports = reports
	m.Chat.CurrentTask = "REQ-11 feature"
	updated, _ := m.Update(flowCompletedMsg{
		State: "approved", Summary: "Flow completed", Plan: "the approved Planner plan",
		Task: "REQ-11 feature",
	})
	m = updated.(Model)
	if len(reports.saved) != 1 || reports.saved[0].Body != "the approved Planner plan" {
		t.Fatalf("plan artifact = %+v", reports.saved)
	}
}

// TestPlanDecisionWithoutACheckpointSaysSo pins that deciding without a
// pending plan says so, and does not fall over.
//
// The guard was already there; what was missing was a test that says the
// screen answers instead of crashing.
func TestPlanDecisionWithoutACheckpointSaysSo(t *testing.T) {
	runner := &testRequirementRunner{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Requirements = runner

	m.Chat.Input.SetValue("/planner approve")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("a decision without a checkpoint must not dispatch")
	}
	if !strings.Contains(m.Chat.StatusMsg, "No hay un plan pendiente") {
		t.Fatalf("the status is %q, want the answer that no plan waits", m.Chat.StatusMsg)
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want none", len(runner.requests))
	}
}

// TestPlanDecisionWithoutTheTaskOfTheFlowSaysSo pins that a checkpoint that
// does not remember the task it came from cannot be decided, and says so.
//
// The runtime compares the task of the decision with the task of the
// lineage. A checkpoint without that task would be rejected with a message
// about the flow, which tells the person nothing about the plan.
func TestPlanDecisionWithoutTheTaskOfTheFlowSaysSo(t *testing.T) {
	runner := &testRequirementRunner{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Requirements = runner
	m.Chat.PendingPlan = &PendingPlan{LineageID: "lineage-31", Revision: 1}

	m.Chat.Input.SetValue("/planner approve")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("a decision without the task of the flow must not dispatch")
	}
	if !strings.Contains(m.Chat.StatusMsg, "no recuerda la tarea") {
		t.Fatalf("the status is %q, want the answer that the task is missing", m.Chat.StatusMsg)
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want none", len(runner.requests))
	}
}

// TestPlanApprovalAfterAConversationCarriesTheTaskOfTheFlow pins that the
// approval travels with the task that produced the plan and not with the last
// message of the conversation.
//
// The runtime compares the task of the decision with the task of the lineage,
// so a chat turn between the plan and the approval used to make the decision
// impossible: the person believed they approved, and the implementer never
// ran.
func TestPlanApprovalAfterAConversationCarriesTheTaskOfTheFlow(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{
		LineageID: "lineage-21", State: "awaiting_plan_approval", Plan: "el plan",
		PlanRevision: 1, AwaitingPlanApproval: true,
	}}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner

	// The formal flow starts with the requirement.
	m.Chat.Input.SetValue("REQ-21: endpoint de ping")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the requirement did not dispatch")
	}
	up, _ = m.Update(cmd().(flowCompletedMsg))
	m = up.(Model)
	if m.Chat.PendingPlan == nil {
		t.Fatal("no plan waits for a decision after the flow")
	}

	// The person talks to the orchestrator before deciding.
	m.Chat.Input.SetValue("una duda sobre el plan")
	up, chatCmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if chatCmd == nil {
		t.Fatal("the conversation did not dispatch")
	}
	up, _ = m.Update(chatCmd())
	m = up.(Model)
	if m.Chat.CurrentTask != "una duda sobre el plan" {
		t.Fatalf("the current task is %q, want the last message of the conversation", m.Chat.CurrentTask)
	}

	// The approval must still carry the requirement.
	m.Chat.Input.SetValue("/planner approve")
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the approval did not dispatch")
	}
	cmd()

	if len(runner.requests) != 2 {
		t.Fatalf("the runner received %d requests, want 2", len(runner.requests))
	}
	decision := runner.requests[1]
	if decision.Task != "REQ-21: endpoint de ping" {
		t.Fatalf("the decision carries the task %q, want the task of the flow", decision.Task)
	}
	if decision.LineageID != "lineage-21" || decision.PlanRevision != 1 {
		t.Fatalf("the decision does not carry the checkpoint: %+v", decision)
	}
}

// TestPlanArtifactKeepsTheTaskOfTheFlowAfterAConversation pins that the plan
// artifact is named after the requirement even when the conversation went on
// after the plan was written.
func TestPlanArtifactKeepsTheTaskOfTheFlowAfterAConversation(t *testing.T) {
	reports := &pReports{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Reports = reports

	m.Chat.CurrentTask = "REQ-31: endpoint de ping"
	up, _ := m.Update(flowCompletedMsg{
		State: "approved", Summary: "Flow completed", Plan: "el plan",
		Task: "REQ-31: endpoint de ping",
	})
	m = up.(Model)

	// The conversation moves on.
	m.Chat.CurrentTask = "una duda sobre el plan"
	up, _ = m.Update(flowCompletedMsg{
		State: "approved", Summary: "Flow completed", Plan: "el plan",
		Task: "REQ-31: endpoint de ping",
	})
	m = up.(Model)

	if len(reports.saved) != 2 {
		t.Fatalf("the chat wrote %d artifacts, want 2", len(reports.saved))
	}
	for i, artifact := range reports.saved {
		if artifact.WorkItem != "REQ-31: endpoint de ping" {
			t.Errorf("artifact %d has the work item %q, want the task of the flow", i, artifact.WorkItem)
		}
	}
}

// TestAFailedFlowLeavesTheRunningRowAsFailed pins that a flow that fails does
// not leave the monitor saying "EN PROCESO" forever.
//
// The row that was running is the one that failed, and the monitor has to say
// so: a badge that says the work is still going, under a line that says it
// failed, is a screen nobody can trust.
func TestAFailedFlowLeavesTheRunningRowAsFailed(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Chat.Steps[0].Status = "running"
	m.Chat.Steps[0].Details = "Coordinando el requerimiento..."

	up, _ := m.Update(flowCompletedMsg{Err: errors.New("el proveedor no respondió")})
	m = up.(Model)

	if m.Chat.Steps[0].Status != "failed" {
		t.Fatalf("the row that was running is %q, want %q", m.Chat.Steps[0].Status, "failed")
	}
	if m.Chat.Steps[0].Details == "" {
		t.Error("the failed row has no detail")
	}
	if m.Chat.Steps[0].Status == "running" {
		t.Error("the monitor still says the flow is running")
	}
}

// TestAFailureWithoutARunningRowInventsNothing pins that a failure that
// happened before any role started does not mark a row.
//
// Marking the first row would be a lie in the other direction: nobody was
// running.
func TestAFailureWithoutARunningRowInventsNothing(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat

	up, _ := m.Update(flowCompletedMsg{Err: errors.New("no hay modelo con adapter")})
	m = up.(Model)

	for i, step := range m.Chat.Steps {
		if step.Status == "failed" {
			t.Fatalf("row %d was marked failed, want no row marked", i)
		}
	}
}

// TestThePlannerWaitingForApprovalSaysWaiting pins that a plan that waits for
// the person does not say "HECHO".
//
// The badge and the detail contradicted each other: "HECHO" next to "esperando
// aprobación", for the whole wait.
func TestThePlannerWaitingForApprovalSaysWaiting(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat

	up, _ := m.Update(flowCompletedMsg{
		LineageID: "lineage-41", PlanRevision: 2, AwaitingPlanApproval: true,
		Plan: "el plan", Task: "REQ-41: endpoint de ping",
	})
	m = up.(Model)

	if m.Chat.Steps[0].Status != "awaiting" {
		t.Fatalf("the orchestrator row is %q, want %q", m.Chat.Steps[0].Status, "awaiting")
	}
	if !strings.Contains(m.Chat.Steps[0].Details, "revisión 2") {
		t.Errorf("the orchestrator row does not name the revision: %q", m.Chat.Steps[0].Details)
	}
}

// TestTheMonitorPaintsTheWaitingState pins that the renderer knows the state
// the flow leaves the orchestrator in.
func TestTheMonitorPaintsTheWaitingState(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Chat.Steps[0].Status = "awaiting"
	m.Chat.Steps[0].Details = "Plan revisión 2; esperando aprobación"

	view := m.View()
	if !strings.Contains(view, "ESPERANDO") {
		t.Fatalf("the monitor does not paint the waiting state: %q", view)
	}
}

// TestARejectedPlanSaysItWasRejected pins that a plan the person rejected
// says so, instead of leaving the row bare.
//
// The decision travels with the message: the terminal state alone does not
// say what happened, because "invalidated" is also the state of a run that
// failed to seal or ran out of budget.
func TestARejectedPlanSaysItWasRejected(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat

	up, _ := m.Update(flowCompletedMsg{
		LineageID: "lineage-42", State: "invalidated", Summary: "Plan rechazado",
		Task: "REQ-42: endpoint de ping", PlanDecision: "reject",
	})
	m = up.(Model)

	if !strings.Contains(m.Chat.Steps[0].Details, "rechazado") {
		t.Fatalf("the orchestrator row does not say the plan was rejected: %q", m.Chat.Steps[0].Details)
	}
}

// TestAnInvalidatedFlowWithoutADecisionDoesNotSayRejected pins that a flow
// that ended invalidated for another reason is not reported as a rejection.
//
// The decision is the only witness that the person rejected the plan. A run
// that failed to seal, or that ran out of budget, ends in the same state —
// and saying "rejected" about it would blame the person for a failure that
// was not theirs.
func TestAnInvalidatedFlowWithoutADecisionDoesNotSayRejected(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat

	up, _ := m.Update(flowCompletedMsg{
		LineageID: "lineage-43", State: "invalidated",
		Summary: "Flujo PDD finalizado con estado invalidated.",
		Task:    "REQ-43: endpoint de ping",
	})
	m = up.(Model)

	if strings.Contains(m.Chat.Steps[0].Details, "rechazado") {
		t.Fatalf("the orchestrator row says the plan was rejected, want no rejection: %q", m.Chat.Steps[0].Details)
	}
}

// TestADecidedPlanStopsWaiting pins that the orchestrator row stops waiting once
// the person decided.
//
// The plan does not wait and work at the same time. A row that says
// "ESPERANDO" while the implementation runs is a monitor that contradicts
// itself in the other direction: S2 would have traded one lie for another.
func TestADecidedPlanStopsWaiting(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{
		LineageID: "lineage-44", State: "approved", Summary: "flow complete",
	}}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Requirements = runner
	m.Chat.PendingPlan = &PendingPlan{LineageID: "lineage-44", Revision: 2, Task: "REQ-44: endpoint de ping"}
	m.Chat.Steps[0].Status = "awaiting"
	m.Chat.Steps[0].Details = "Plan revisión 2; esperando aprobación"
	m.Chat.Input.SetValue("/planner approve")

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)

	if m.Chat.Steps[0].Status == "awaiting" {
		t.Fatalf("the orchestrator row still waits after the decision: %q", m.Chat.Steps[0].Status)
	}
	if !strings.Contains(m.Chat.Steps[0].Details, "aprobado") {
		t.Errorf("the orchestrator row does not name the approval: %q", m.Chat.Steps[0].Details)
	}
}

func TestChatSyncRoleAgentsDisplaysDynamicModelsAndModes(t *testing.T) {
	stub := &stubConfig{
		assignments: governance.RoleAssignments{
			OrchestratorModel: "claude-3-7-sonnet",
			ImplementerModel:  "gemini-2.0-flash",
			ReviewerModel:     "minimax-m2.7",
		},
		catalog: []governance.ModelCatalogEntry{
			{ID: "claude-3-7-sonnet", DisplayName: "Claude 3.7 Sonnet", Provider: "claude"},
			{ID: "gemini-2.0-flash", DisplayName: "Gemini 2.0 Flash", Provider: "antigravity"},
			{ID: "minimax-m2.7", DisplayName: "MiniMax M2.7", Provider: "minimax"},
		},
		modes: map[string]string{
			"claude":      "cli",
			"antigravity": "cli",
			"minimax":     "api",
		},
	}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Config = stub

	view := m.View()

	if !strings.Contains(view, "Claude 3.7 Sonnet") || !strings.Contains(view, "[CLI]") {
		t.Errorf("view missing orchestrator model with mode tag: %s", view)
	}
	if !strings.Contains(view, "Gemini 2.0 Flash") || !strings.Contains(view, "[CLI]") {
		t.Errorf("view missing implementer model with mode tag: %s", view)
	}
	if !strings.Contains(view, "MiniMax M2.7") || !strings.Contains(view, "[API]") {
		t.Errorf("view missing reviewer model with mode tag: %s", view)
	}
	if strings.Contains(view, "Planificador") {
		t.Errorf("view must not contain Planificador row: %s", view)
	}
}

func TestChatToggleSidePanelWithTab(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat

	if m.Chat.SideTab != SidePanelKanban {
		t.Fatalf("default side tab = %v, want SidePanelKanban", m.Chat.SideTab)
	}

	view := m.View()
	if !strings.Contains(view, "Monitor de Ejecución") {
		t.Errorf("initial view missing kanban header: %s", view)
	}
	if !strings.Contains(view, "[Tab] Live Feed") {
		t.Errorf("initial view missing [Tab] Live Feed key hint: %s", view)
	}

	// Press Tab to toggle to Live Feed
	up, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = up.(Model)

	if m.Chat.SideTab != SidePanelLiveFeed {
		t.Fatalf("side tab after Tab = %v, want SidePanelLiveFeed", m.Chat.SideTab)
	}

	view = m.View()
	if !strings.Contains(view, "Live Feed") {
		t.Errorf("live feed view missing live feed header: %s", view)
	}
	if !strings.Contains(view, "[Tab] Monitor Kanban") {
		t.Errorf("live feed view missing [Tab] Monitor Kanban key hint: %s", view)
	}

	// Stream an agent line
	up, _ = m.Update(agentLiveLineMsg{Role: "Implementador", Line: "▸ editando archivo main.go"})
	m = up.(Model)

	view = m.View()
	if !strings.Contains(view, "Live Feed: Implementador") {
		t.Errorf("view missing active role in header: %s", view)
	}
	if !strings.Contains(view, "editando archivo main.go") {
		t.Errorf("view missing streamed agent line: %s", view)
	}

	// Press Tab to toggle back to Kanban
	up, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = up.(Model)
	if m.Chat.SideTab != SidePanelKanban {
		t.Fatalf("side tab after second Tab = %v, want SidePanelKanban", m.Chat.SideTab)
	}
}

// TestPendingProposalIsAskedByConversation proves that the chat recovers the
// pending plan of its own conversation, not the latest one of the workspace
// (ADR 0039 D6).
func TestPendingProposalIsAskedByConversation(t *testing.T) {
	for _, session := range []string{"chat-a", "chat-b"} {
		t.Run(session, func(t *testing.T) {
			conversations := &fakeConversations{sessionID: session}
			runner := &testRequirementRunner{pending: &PendingPlan{
				LineageID: "lin-" + session, Revision: 1, Task: "REQ " + session,
			}}
			m := chatWithOrchestrator(t, &fakeOrchestrator{}, conversations)
			m.Requirements = runner

			cmd := m.loadConversationCmd()
			if cmd == nil {
				t.Fatal("the conversation did not load")
			}
			up, _ := m.Update(cmd())
			m = up.(Model)

			if len(runner.scopes) != 1 || runner.scopes[0].ChatSessionID != session {
				t.Fatalf("the pending lookup asked for %#v, want %s", runner.scopes, session)
			}
			if m.Chat.PendingPlan == nil || m.Chat.PendingPlan.LineageID != "lin-"+session {
				t.Fatalf("recovered plan = %#v, want the one of %s", m.Chat.PendingPlan, session)
			}
		})
	}
}

// TestRecoveredPendingPlanCarriesItsIdentity pins that a plan recovered in a
// conversation is recognizable: lineage, revision and task travel with it, so
// an approval taken elsewhere is not indistinguishable.
func TestRecoveredPendingPlanCarriesItsIdentity(t *testing.T) {
	conversations := &fakeConversations{sessionID: "chat-1"}
	runner := &testRequirementRunner{pending: &PendingPlan{
		LineageID: "lineage-77", Revision: 3, Task: "REQ-77: endpoint de ping",
	}}
	m := chatWithOrchestrator(t, &fakeOrchestrator{}, conversations)
	m.Requirements = runner

	up, _ := m.Update(m.loadConversationCmd()())
	m = up.(Model)

	if len(m.Chat.Messages) == 0 {
		t.Fatal("the recovered plan left no message")
	}
	last := m.Chat.Messages[len(m.Chat.Messages)-1]
	for _, want := range []string{"lineage-77", "revisión 3", "REQ-77: endpoint de ping"} {
		if !strings.Contains(last.Content, want) {
			t.Errorf("the recovered message does not name %q: %q", want, last.Content)
		}
	}
	if last.LineageID != "lineage-77" {
		t.Errorf("the recovered message carries lineage %q, want lineage-77", last.LineageID)
	}
	if !strings.Contains(m.Chat.StatusMsg, "lineage-77") {
		t.Errorf("the status line does not name the pending lineage: %q", m.Chat.StatusMsg)
	}
}

// TestRecoveredPendingPlanErrorIsShown pins that an ambiguous pending lookup
// is reported instead of silently recovering nothing.
func TestRecoveredPendingPlanErrorIsShown(t *testing.T) {
	conversations := &fakeConversations{sessionID: "chat-1"}
	runner := &testRequirementRunner{err: errors.New("2 proposals await a decision")}
	m := chatWithOrchestrator(t, &fakeOrchestrator{}, conversations)
	m.Requirements = runner

	up, _ := m.Update(m.loadConversationCmd()())
	m = up.(Model)

	if m.Chat.PendingPlan != nil {
		t.Fatalf("an ambiguous lookup installed a plan: %#v", m.Chat.PendingPlan)
	}
	if !strings.Contains(m.Chat.StatusMsg, "No se pudo recuperar el plan pendiente") {
		t.Errorf("the status line hides the failure: %q", m.Chat.StatusMsg)
	}
}

// TestRequirementIsRefusedWhileAPlanWaits pins that REQ-XX does not open a
// second flow while one plan is pending: the pending one is decided first.
func TestRequirementIsRefusedWhileAPlanWaits(t *testing.T) {
	runner := &testRequirementRunner{}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Requirements = runner
	m.Chat.PendingPlan = &PendingPlan{LineageID: "lineage-3", Revision: 2, Task: "REQ-3: first"}

	m.Chat.Input.SetValue("REQ-4: second")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)

	if cmd != nil {
		t.Fatal("REQ-XX started a second flow while a plan was waiting")
	}
	if len(runner.requests) != 0 {
		t.Fatalf("the runner received %d requests, want 0", len(runner.requests))
	}
	if !strings.Contains(m.Chat.StatusMsg, "pendiente de decisión") || !strings.Contains(m.Chat.StatusMsg, "lineage-3") {
		t.Errorf("the refusal does not name the pending plan: %q", m.Chat.StatusMsg)
	}
}

// TestPlanCheckpointMessageCarriesItsIdentity pins that the plan message says
// which proposal it is, not only that a plan exists.
func TestPlanCheckpointMessageCarriesItsIdentity(t *testing.T) {
	m := New(&pDetector{})
	m.Screen = ScreenChat

	up, _ := m.Update(flowCompletedMsg{
		LineageID: "lineage-5", PlanRevision: 2, Plan: "el plan", Task: "REQ-5: ping",
		AwaitingPlanApproval: true,
	})
	m = up.(Model)

	last := m.Chat.Messages[len(m.Chat.Messages)-1]
	for _, want := range []string{"lineage-5", "revisión 2", "REQ-5: ping"} {
		if !strings.Contains(last.Content, want) {
			t.Errorf("the plan message does not name %q: %q", want, last.Content)
		}
	}
}

// TestConversationalTurnUsesTheTaskConversation pins that a pending plan moves
// the chat to the conversation of its task: the turn is stored there, not in
// the general thread (ADR 0041 D1/D2).
func TestConversationalTurnUsesTheTaskConversation(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "respuesta", SessionID: "sesion-task"},
	}}
	conversations := &fakeConversations{
		sessionID: "chat-general",
		sessions:  map[string]string{"REQ-1: tarea": "chat-task"},
	}
	m := chatWithOrchestrator(t, orchestrator, conversations)
	m.Chat.PendingPlan = &PendingPlan{LineageID: "lin-1", Revision: 1, Task: "REQ-1: tarea"}

	m.Chat.Input.SetValue("una duda")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)

	want := ConversationScope{TaskID: "REQ-1: tarea", LineageID: "lin-1"}
	if len(conversations.asked) == 0 || conversations.asked[0] != want {
		t.Fatalf("the turn asked for %#v, want the task scope %#v", conversations.asked, want)
	}
	if len(conversations.savedTo) == 0 || conversations.savedTo[0] != "chat-task" {
		t.Fatalf("the turn stored to %#v, want the task conversation", conversations.savedTo)
	}
}

// TestFormalFlowAndPlanDecisionCarryTheActiveConversation proves that the
// lineage is bound to the active conversation, both when the flow starts and
// when the waiting plan is decided (ADR 0041 D2).
func TestFormalFlowAndPlanDecisionCarryTheActiveConversation(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{
		LineageID: "lin-2", State: "awaiting_plan_approval", Plan: "el plan",
		PlanRevision: 1, AwaitingPlanApproval: true, Summary: "plan",
	}}
	conversations := &fakeConversations{
		sessionID: "chat-general",
		sessions:  map[string]string{"REQ-2: tarea": "chat-task"},
	}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.Requirements = runner
	m.Conversations = conversations

	m.Chat.Input.SetValue("REQ-2: tarea")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the requirement did not dispatch")
	}
	up, _ = m.Update(cmd().(flowCompletedMsg))
	m = up.(Model)
	if m.Chat.PendingPlan == nil {
		t.Fatal("the plan did not wait for a decision")
	}

	m.Chat.Input.SetValue("/planner approve")
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the decision did not dispatch")
	}
	cmd()

	if len(runner.requests) != 2 {
		t.Fatalf("the runner received %d requests, want 2", len(runner.requests))
	}
	for i, request := range runner.requests {
		if request.ChatSessionID != "chat-task" {
			t.Errorf("request %d carries the conversation %q, want chat-task", i, request.ChatSessionID)
		}
	}
}

// TestPendingPlanIsRecoveredFromItsTaskConversation proves that reopening the
// chat finds a waiting plan stored in a task conversation, and opens that
// conversation instead of the general thread.
func TestPendingPlanIsRecoveredFromItsTaskConversation(t *testing.T) {
	scope := ConversationScope{TaskID: "REQ-3: tarea", LineageID: "lin-3"}
	conversations := &fakeConversations{
		sessionID: "chat-general",
		scopes:    []StoredConversation{{Scope: scope, SessionID: "chat-task"}},
	}
	runner := &testRequirementRunner{
		pending:    &PendingPlan{LineageID: "lin-3", Revision: 2, Task: scope.TaskID},
		pendingFor: "chat-task",
	}
	m := chatWithOrchestrator(t, &fakeOrchestrator{}, conversations)
	m.Requirements = runner

	cmd := m.loadConversationCmd()
	if cmd == nil {
		t.Fatal("the conversation did not load")
	}
	up, _ := m.Update(cmd())
	m = up.(Model)

	if m.Chat.Conversation != scope {
		t.Fatalf("the active conversation is %#v, want %#v", m.Chat.Conversation, scope)
	}
	if m.Chat.PendingPlan == nil || m.Chat.PendingPlan.LineageID != "lin-3" {
		t.Fatalf("recovered plan = %#v, want the one of the task conversation", m.Chat.PendingPlan)
	}
	if len(conversations.readFrom) == 0 || conversations.readFrom[len(conversations.readFrom)-1] != "chat-task" {
		t.Fatalf("the chat read %#v, want the task conversation", conversations.readFrom)
	}
}

// TestTUITurnPersistsTaskIdentity pins S3: the messages the TUI stores carry
// the identity of the active conversation instead of an empty one (ADR 0041
// D3).
func TestTUITurnPersistsTaskIdentity(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "respuesta", SessionID: "sesion-task"},
	}}
	conversations := &fakeConversations{sessionID: "chat-general"}
	m := chatWithOrchestrator(t, orchestrator, conversations)
	m.Chat.Conversation = ConversationScope{TaskID: "REQ-1: tarea", LineageID: "lin-1"}

	m.Chat.Input.SetValue("una duda")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)

	if len(conversations.messages) != 2 {
		t.Fatalf("the conversation stored %d messages, want the question and the answer", len(conversations.messages))
	}
	for i, msg := range conversations.messages {
		if msg.TaskID != "REQ-1: tarea" || msg.LineageID != "lin-1" {
			t.Errorf("message %d carries identity %q/%q, want REQ-1: tarea/lin-1", i, msg.TaskID, msg.LineageID)
		}
	}
}

// TestConversationalTurnWithoutTaskKeepsNoIdentity pins the other half of D3:
// without a task the chat does not invent one.
func TestConversationalTurnWithoutTaskKeepsNoIdentity(t *testing.T) {
	orchestrator := &fakeOrchestrator{turn: OrchestratorTurn{
		Provider: "claude", Model: "opus",
		Response: run_flow.ProviderResponse{Output: "respuesta"},
	}}
	conversations := &fakeConversations{sessionID: "chat-general"}
	m := chatWithOrchestrator(t, orchestrator, conversations)

	m.Chat.Input.SetValue("hola")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	up, _ = m.Update(cmd().(conversationalResponseMsg))
	m = up.(Model)

	if len(conversations.messages) != 2 {
		t.Fatalf("the conversation stored %d messages, want 2", len(conversations.messages))
	}
	for i, msg := range conversations.messages {
		if msg.TaskID != "" || msg.LineageID != "" {
			t.Errorf("message %d invented identity %q/%q", i, msg.TaskID, msg.LineageID)
		}
	}
}

// TestFormalTurnsArePersistedOnceWithIdentity pins S4: the plan, the decision
// and the result are stored in the task conversation with their identity, and
// each turn is stored exactly once.
func TestFormalTurnsArePersistedOnceWithIdentity(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{
		LineageID: "lin-9", State: "awaiting_plan_approval", Plan: "el plan del planner",
		PlanRevision: 1, AwaitingPlanApproval: true, Summary: "plan",
	}}
	conversations := &fakeConversations{
		sessionID: "chat-general",
		sessions:  map[string]string{"REQ-9: tarea": "chat-task"},
	}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner
	m.Conversations = conversations

	// The requirement produces the plan that waits for a decision.
	m.Chat.Input.SetValue("REQ-9: tarea")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the requirement did not dispatch")
	}
	up, _ = m.Update(cmd().(flowCompletedMsg))
	m = up.(Model)
	if m.Chat.PendingPlan == nil {
		t.Fatal("the plan did not wait for a decision")
	}

	// The decision produces the result.
	runner.result = RequirementResult{LineageID: "lin-9", State: "approved", Summary: "implementado"}
	m.Chat.Input.SetValue("/planner approve")
	up, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the decision did not dispatch")
	}
	up, _ = m.Update(cmd().(flowCompletedMsg))
	m = up.(Model)

	want := []struct{ role, content string }{
		{"user", "REQ-9: tarea"},
		{"assistant", ""}, // the plan: its content is checked below
		{"user", "/planner approve"},
		{"assistant", "implementado"},
	}
	if len(conversations.messages) != len(want) {
		t.Fatalf("the conversation stored %d messages, want %d: %+v", len(conversations.messages), len(want), conversations.messages)
	}
	for i, expected := range want {
		msg := conversations.messages[i]
		if msg.Role != expected.role {
			t.Errorf("message %d role = %q, want %q", i, msg.Role, expected.role)
		}
		if expected.content != "" && msg.Content != expected.content {
			t.Errorf("message %d content = %q, want %q", i, msg.Content, expected.content)
		}
	}
	plan := conversations.messages[1]
	if !strings.Contains(plan.Content, "el plan del planner") || plan.TaskID != "REQ-9: tarea" || plan.LineageID != "lin-9" {
		t.Errorf("the plan was stored without its identity: %+v", plan)
	}
	decision := conversations.messages[2]
	if decision.TaskID != "REQ-9: tarea" || decision.LineageID != "lin-9" {
		t.Errorf("the decision was stored without its identity: %+v", decision)
	}
	for i, session := range conversations.savedTo {
		if session != "chat-task" {
			t.Errorf("turn %d was stored in %q, want the task conversation", i, session)
		}
	}
	seen := map[string]int{}
	for _, msg := range conversations.messages {
		seen[msg.Role+":"+msg.Content]++
	}
	for turn, count := range seen {
		if count > 1 {
			t.Errorf("turn %q was stored %d times", turn, count)
		}
	}
}

// TestReopenedChatShowsTheStoredPlanWithItsLineage proves that the plan a
// formal turn stored is the one a reopened chat shows, with its identity.
func TestReopenedChatShowsTheStoredPlanWithItsLineage(t *testing.T) {
	scope := ConversationScope{TaskID: "REQ-4: tarea", LineageID: "lin-4"}
	conversations := &fakeConversations{
		sessionID: "chat-general",
		scopes:    []StoredConversation{{Scope: scope, SessionID: "chat-task"}},
		stored: []ChatMessage{
			{Role: "user", Content: "REQ-4: tarea", TaskID: "REQ-4: tarea"},
			{Role: "assistant", Content: "Plan (lineage lin-4 · revisión 1 · tarea REQ-4: tarea)", TaskID: "REQ-4: tarea", LineageID: "lin-4"},
		},
	}
	m := chatWithOrchestrator(t, &fakeOrchestrator{}, conversations)
	m.Requirements = &testRequirementRunner{
		pending:    &PendingPlan{LineageID: "lin-4", Revision: 1, Task: scope.TaskID},
		pendingFor: "chat-task",
	}

	cmd := m.loadConversationCmd()
	if cmd == nil {
		t.Fatal("the conversation did not load")
	}
	up, _ := m.Update(cmd())
	m = up.(Model)

	if m.Chat.Conversation != scope {
		t.Fatalf("the active conversation is %#v, want %#v", m.Chat.Conversation, scope)
	}
	if len(m.Chat.Messages) < 2 || m.Chat.Messages[1].LineageID != "lin-4" {
		t.Fatalf("reopened messages = %#v, want the stored plan with its lineage", m.Chat.Messages)
	}
	if m.Chat.PendingPlan == nil || m.Chat.PendingPlan.LineageID != "lin-4" {
		t.Fatalf("the pending plan was not recovered: %#v", m.Chat.PendingPlan)
	}
}

// TestFormalTurnPersistFailureIsReported pins that a conversation that cannot
// be written says so instead of losing the turn silently.
func TestFormalTurnPersistFailureIsReported(t *testing.T) {
	runner := &testRequirementRunner{result: RequirementResult{LineageID: "lin-5", State: "approved", Summary: "hecho"}}
	conversations := &fakeConversations{sessionID: "chat-general", saveErr: errors.New("disco lleno")}
	m := New(&pDetector{})
	m.Screen = ScreenChat
	m.State.Credentials = []string{"claude"}
	m.Requirements = runner
	m.Conversations = conversations

	m.Chat.Input.SetValue("REQ-5: tarea")
	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the requirement did not dispatch")
	}
	msg := cmd().(flowCompletedMsg)
	if msg.PersistErr == nil {
		t.Fatal("the failure to store the turn was lost")
	}
	up, _ = m.Update(msg)
	m = up.(Model)

	if !strings.Contains(m.Chat.StatusMsg, "disco lleno") {
		t.Errorf("the status line %q does not report the store failure", m.Chat.StatusMsg)
	}
}
