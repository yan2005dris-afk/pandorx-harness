package run_flow

import (
	"io"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// RunFlowRequest is the input the inbound adapters (CLI, TUI) hand to the
// Service.
type RunFlowRequest struct {
	// WorkspaceDir is the workspace root used by provider capability materializers.
	// Empty means the current working directory.
	WorkspaceDir string

	// FlowSpec is the parsed and validated flow definition.
	FlowSpec *orchestration.FlowSpec

	// Task is the user-provided natural-language description of the work.
	Task string

	// ChatSessionID is the conversation that starts the flow. It is stored
	// on the lineage so a pending proposal is recovered by its conversation
	// and not by the workspace (ADR 0039 D6).
	ChatSessionID string

	// IntentText carries the user message before recalled context is appended.
	IntentText string

	// LineageID is empty for a new flow. To continue a persisted Planner
	// checkpoint, provide the lineage and an explicit PlanDecision bound to
	// PlanRevision.
	LineageID string

	// PlanDecision is an explicit human decision for a persisted PDD plan.
	// It is empty when starting a flow and one of approve, request_changes,
	// or reject when continuing a lineage.
	PlanDecision string
	PlanRevision int
	PlanFeedback string

	// ApprovalKey is the optional client-supplied idempotency key of the
	// decision. Empty derives it deterministically from the proposal
	// identity and the decision (ADR 0039 D3).
	ApprovalKey string

	// Providers is the registry the Service resolves ProviderRef entries
	// against. The Service fails fast at Run() if a FlowSpec references a
	// provider name not present here.
	Providers []Provider

	// CapabilityResolver is optional. When provided, each profile referenced
	// by the flow is resolved once before any provider executes.
	CapabilityResolver CapabilityResolver

	// Sink is where finalized Lineages are persisted.
	Sink LineageSink

	// StorePath is the file the Sink persists to, when the caller knows it.
	// The prompt of a step points at it, so the agent that reads a referenced
	// output knows where the store is.
	StorePath string

	// CorrectionBudgetLines overrides the domain default
	// (MaxCorrectionChangedLines=200). Zero means use the default.
	CorrectionBudgetLines int

	// ModelContextWindows maps a model id to its context window in tokens.
	// The assembler resolves the window of the model that runs each step, not
	// the orchestrator's; an absent model is an unknown window (ADR 0045 D5).
	ModelContextWindows map[string]int

	// RequiredCapabilities are adapter capabilities every provider that runs a
	// step must declare. They select a safe path (replay instead of a session,
	// a fallback candidate that also satisfies them); they never authorize,
	// because the role guard and the policy remain the boundary (ADR 0044 D7).
	// Empty imposes nothing. Unknown names are rejected before any step runs.
	RequiredCapabilities []string

	// DirectFulfillment, when true, skips the implementer and reviewer
	// phases and seals the lineage in StateApproved with only the
	// orchestrator step. The v0.1 state machine cannot run the reviewer
	// without a preceding implementer; consumers that want a review-lite
	// path can enable this toggle to keep the orchestrator output in the
	// lineage while avoiding the cost of the implementer/reviewer.
	DirectFulfillment bool

	// LearningsSink receives the ## Aprendizajes section of an implementer
	// output, when one is present. Nil keeps the old behavior: no
	// persistence, no failure.
	LearningsSink LearningsSink

	// LearningsSlug names the work item the learnings belong to, for the
	// provenance pointer pdd/active/<slug>/apply.md.
	LearningsSlug string

	// RequireReviewApproval, when true, pauses the flow after the implementer
	// finishes and waits for a human review decision before proceeding to reviewer lenses.
	RequireReviewApproval bool

	// ReviewDecision is the human decision when resuming from the checkpoint.
	// One of: "approve", "request_changes", "reject".
	ReviewDecision string

	// ReviewFeedback is free-form feedback from the human reviewer.
	ReviewFeedback string

	// recallTracker accumulates automatic memory usage for this flow.
	recallTracker *recallTracker

	// executionSeed is the durable consumption of the Job before this
	// attempt, projected from its sealed steps. It is empty for a flow that
	// runs outside a Job; a delegated run fills it so a retry continues the
	// same ledger instead of starting a new one (ADR 0046 D1/D2).
	executionSeed []sdomain.ExecutionEntry

	// LiveWriter receives real-time output streaming during provider CLI execution.
	LiveWriter io.Writer

	// FailoverStrategy controls how the Service reacts when a provider call
	// fails with a quota-exhaustion or rate-limiting error. When nil, the
	// Service uses StrictFailoverStrategy (legacy behavior: propagate error).
	FailoverStrategy FailoverStrategy

	// LegacyTemplateVars opts into the pre-registry substitution behaviour
	// (ADR 0034 §4): an unknown placeholder stays literal and the package is
	// marked degraded as unresolved_unknown. The zero value is strict and is
	// the target contract.
	LegacyTemplateVars bool

	// capabilityRecords is populated by Run for providers that support native
	// capability materialization. Callers should leave it nil.
	capabilityRecords map[string]CapabilityRecords
}

// CapabilityRecords contains full catalog records for one selected profile.
// It is deliberately outside domain so catalog storage and provenance remain
// provider-neutral and unchanged.
type CapabilityRecords struct {
	Profile    governance.AgentProfile
	Skills     []governance.Skill
	MCPServers []governance.MCPServer
	// ToolAllowlist mirrors the profile allowlist so materializers can
	// hand it to the MCP servers of the role. Empty means unrestricted.
	ToolAllowlist []string
}

// RunFlowResult is what Run returns.
type RunFlowResult struct {
	PlanningReason       string
	PlanningQuestion     string
	Lineage              *orchestration.Lineage
	Receipt              orchestration.Receipt
	StepsExecuted        int
	TerminalState        sdomain.State
	AwaitingPlanApproval bool
	PlanRevision         int
	// PlanReview holds the early review findings when review_plan is enabled.
	PlanReview             *orchestration.PlanReviewResult `json:"plan_review,omitempty"`
	AwaitingReviewApproval bool

	// ApprovalID is the refinement approval that decided this checkpoint.
	// Replayed reports that the decision was already recorded and no work
	// ran again (ADR 0039 D4).
	ApprovalID string
	Replayed   bool
}

// renderContext is the template substitution map built per step.
type renderContext struct {
	Task string
	// PreviousOutput is the reference to the output of the previous step, not
	// the output itself. The prompt carries directions.
	PreviousOutput PreviousOutputRef
	Vars           map[string]string
	// Lens tag for reviewer steps, available to templates as {{lens}}.
	Lens orchestration.Lens
	// LensMandate is what the lens is responsible for looking at, available
	// to templates as {{lens_mandate}} and prepended to the prompt of the
	// reviewer.
	//
	// A lens that is only named is not enforced: the reviewer receives
	// "specs-contract" and has to guess what that means, so every lens
	// becomes the same lens. The mandate is the one sentence that says what
	// to look at, and it is the difference between five lenses and one.
	LensMandate string
	// ProjectProfile is the context of the project the flow runs on,
	// available to templates as {{project_profile}} and prepended to the
	// prompt of the orchestrator.
	ProjectProfile string
	// RetrievedContext is the raw project-memory context retrieved by the
	// automatic pre-hook. It is exposed to templates as {{retrieved_context}}
	// (formatted as the "[Contexto recordado del proyecto]:" block) and, when
	// the template does not reference it, prepended to the prompt.
	RetrievedContext string
	// MemoryBudgets is what the recall producer reported about its caps.
	MemoryBudgets []ContextBudgetUsage
	lineage       *orchestration.Lineage
	recallTracker *recallTracker
}

// toMap flattens a renderContext for prompt-template substitution.
func (rc renderContext) toMap() map[string]string {
	out := make(map[string]string, len(rc.Vars)+5)
	for k, v := range rc.Vars {
		out[k] = v
	}
	out["task"] = rc.Task
	out["previous_output"] = rc.PreviousOutput.Render()
	if _, ok := out["plan_feedback"]; !ok {
		out["plan_feedback"] = ""
	}
	if rc.Lens != "" {
		out["lens"] = string(rc.Lens)
	}
	if rc.LensMandate != "" {
		out["lens_mandate"] = rc.LensMandate
	}
	if rc.ProjectProfile != "" {
		out["project_profile"] = rc.ProjectProfile
	}
	// S1: expose the retrieved memory so a template may place
	// {{retrieved_context}} where the agent needs it. The empty value keeps
	// a template that references it from leaking the placeholder when there
	// is no memory to inject.
	out["retrieved_context"] = FormatRetrievedContext(rc.RetrievedContext)
	return out
}
