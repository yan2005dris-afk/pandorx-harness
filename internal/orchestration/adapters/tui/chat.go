package tui

import (
	"github.com/charmbracelet/bubbles/textinput"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// ChatMessage represents a single message in the TUI chat view.
type ChatMessage struct {
	// ID is the identity the store gave the message; it is empty for a turn
	// that was never persisted (ADR 0045 D3).
	ID string
	// Sequence is the persisted order of the message.
	Sequence int
	Role     string // "user", "assistant" or "system"
	Content  string
	// TaskID and LineageID are the identity of the work item the message
	// belongs to, when the chat knows it. The conversation store persists
	// them so a message is attributable after reopening the chat.
	TaskID    string
	LineageID string
	// Formal marks a turn written by the formal flow. Compaction never
	// replaces it (ADR 0045 D4).
	Formal bool
}

// TurnProvenance is what a conversational turn cost and who answered it.
//
// The provenance is not decoration: the project declared, in its own init,
// that it wants the tokens of every role and every model accounted for.
type TurnProvenance struct {
	Provider   string
	Model      string
	TokensIn   int
	TokensOut  int
	CostUSD    float64
	DurationMs int64
	// SessionResumed reports that the turn continued the session instead
	// of opening a new one.
	SessionResumed bool
	// Workspace reports that the provider can read the files of the
	// project. A provider that cannot is told so, instead of being left
	// to invent what the documentation says.
	Workspace bool
}

// FlowStepStatus tracks the progress of a role in the triad.
type FlowStepStatus struct {
	Role    string // "Orquestador", "Implementador", "Reviewer"
	Agent   string // "Claude / Pi", "Gemini / OpenCode", "Docker AST", etc.
	Status  string // "idle", "running", "awaiting", "completed", "failed"
	Details string
}

// WizardState holds the interactive onboarding questionnaire.
type WizardState struct {
	Active    bool
	Stage     int // 0 to 7
	Cursor    int
	Questions []project.Question
	Answers   map[string]string
}

// SidePanelTab selects which view is active in the right-hand monitor column.
type SidePanelTab int

const (
	SidePanelKanban SidePanelTab = iota
	SidePanelLiveFeed
)

// ChatState holds the interaction state for the chat and flow execution view.
type ChatState struct {
	Input       textinput.Model
	Messages    []ChatMessage
	Steps       []FlowStepStatus
	Running     bool
	CurrentTask string
	StatusMsg   string
	Scroll      int // Scroll offset for chat conversation
	// ScrollToBottom pins the conversation to the last message. It is on
	// while the person has not decided to read the past, and it is off
	// once they scroll up: a conversation that jumps back down every time
	// the orchestrator answers is a conversation nobody can read.
	ScrollToBottom bool
	Wizard         WizardState
	PendingPlan    *PendingPlan
	// SideTab is the active view in the monitor column: Kanban or LiveFeed.
	SideTab SidePanelTab
	// LiveLines holds trailing output lines streamed by active agents.
	LiveLines []string
	// LiveRole is the role currently streaming output.
	LiveRole string
	// ProviderSessionID is the session the conversational orchestrator
	// answers in. It is empty until a provider opens one, and it is the
	// same one for every turn of the conversation.
	ProviderSessionID string
	// Conversation is the work scope the chat is writing to: the general
	// thread, or the task conversation adopted by a flow or a waiting plan.
	Conversation ConversationScope
	// LastTurn is the provenance of the last conversational turn.
	LastTurn TurnProvenance
}

// PendingPlan binds explicit chat actions to one persisted lineage revision.
type PendingPlan struct {
	LineageID string
	Revision  int
	// Task is the request that produced the checkpoint. It is the task of
	// the flow and not the last message of the conversation: the runtime
	// compares it with the task of the lineage, and the conversation keeps
	// going while a plan waits for a decision.
	Task string
}

// PendingScope is the identity a pending proposal is recovered by: the
// conversation and the task that produced it (ADR 0039 D6).
//
// An empty field is not a wildcard. A proposal is bound to the conversation
// that produced it, so a legacy proposal without identity does not belong to
// every conversation.
type PendingScope struct {
	ChatSessionID string
	TaskSlug      string
}

// Matches reports whether a proposal with the given identity belongs to the
// scope. The conversation and the task are alternative claims on the same
// proposal: either one that the proposal carries is enough.
func (s PendingScope) Matches(chatSessionID, taskSlug string) bool {
	if s.ChatSessionID != "" && chatSessionID != "" && s.ChatSessionID == chatSessionID {
		return true
	}
	return s.TaskSlug != "" && taskSlug != "" && s.TaskSlug == taskSlug
}

// newChatState initializes the chat screen components.
func newChatState() ChatState {
	ti := textinput.New()
	ti.Placeholder = "Escribe un mensaje, comando (!clear, /modelos, /mcp) o requerimiento..."
	ti.Focus()
	ti.CharLimit = 500
	ti.Width = 60

	return ChatState{
		Input:    ti,
		Messages: []ChatMessage{},
		Steps: []FlowStepStatus{
			{Role: "Orquestador", Agent: "Claude / Pi", Status: "idle"},
			{Role: "Implementador", Agent: "OpenCode / Gemini", Status: "idle"},
			{Role: "Reviewer", Agent: "Seguridad & Calidad", Status: "idle"},
		},
		StatusMsg: "Listo para recibir instrucciones.",
		Wizard: WizardState{
			Questions: project.StageQuestions(),
			Answers:   make(map[string]string),
		},
	}
}

// stepProgressMsg updates one of the flow steps.
type stepProgressMsg struct {
	StepIndex int
	Status    string
	Details   string
}

// agentLiveLineMsg streams a real-time output line from an executing agent.
type agentLiveLineMsg struct {
	Role string
	Line string
}

// flowCompletedMsg signals that the flow has finished.
type flowCompletedMsg struct {
	Summary              string
	Err                  error
	LineageID            string
	State                string
	Plan                 string
	PlanRevision         int
	AwaitingPlanApproval bool
	// PlanReview holds the early review findings when review_plan is enabled.
	PlanReview *orchestration.PlanReviewResult
	// Task is the request that produced the run. It travels with the
	// checkpoint so that a decision is made against the task of the flow
	// and not against the last message of the conversation.
	Task string
	// PlanDecision is the human decision that was submitted with this run:
	// "approve", "request_changes" or "reject".
	//
	// It travels with the message because the terminal state alone does not
	// say what happened: "invalidated" is also the state of a run that
	// failed to seal or ran out of budget, and a rejected plan is not the
	// same thing as a flow that stopped for another reason.
	PlanDecision string
	// The provenance of the run, when it came from a provider: what
	// answered, with what model and at what cost.
	Provider   string
	Model      string
	TokensIn   int
	TokensOut  int
	CostUSD    float64
	DurationMs int64
	// PersistErr is the failure of saving the formal turn in the
	// conversation. The result is delivered anyway: a store that cannot be
	// written does not un-run what the flow did.
	PersistErr error
}
