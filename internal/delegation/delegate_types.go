package delegation

import (
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	"github.com/yan2005dris-afk/pandorx/internal/state"
	"time"
)

// DelegateRequest describes work to delegate or a paused delegation to resume.
type DelegateRequest struct {
	Role                  string
	Task                  string
	Phase                 string
	Ticket                string
	GroupID               string
	AuthorizePRReview     *bool
	BaseBranch            string
	Resume                bool
	Skills                []string
	Background            bool
	Model                 string
	RequireReviewApproval *bool
	ReviewDecision        string
	ReviewFeedback        string
	// AcceptTaskDrift lets a resumed review proceed when the task changed
	// after it was frozen. Without it the drift is a typed error.
	AcceptTaskDrift bool
	// ApprovalKey is the optional idempotency key of the review decision.
	ApprovalKey    string
	TargetID       string
	IdempotencyKey string
	// ExecutionRunID is the run this execution belongs to; the lineage
	// persists it as an opaque reference.
	ExecutionRunID string
	MaxAttempts    int
	Priority       int // orders background jobs at claim time: higher runs first
	// ExecutionTimeout is the per-attempt execution budget: nil keeps the
	// conservative default, 0 disables it and a positive value caps it.
	ExecutionTimeout *time.Duration
	// ExecutionBudget caps tokens, cost and turns of the execution. The
	// ticket's declaration can only tighten it (ADR 0046 D1).
	ExecutionBudget state.ExecutionBudget
	// ExecutionSeed is the consumption the Job already accumulated before
	// this attempt, projected from its sealed steps. It continues the single
	// ledger of the execution across retries (ADR 0046 D2).
	ExecutionSeed []state.ExecutionEntry
	// BudgetLines is the inherited cap of the correction budget, in changed
	// lines (0 = no additional cap). The ticket's own cap is applied on top:
	// the effective budget is the tightest of both.
	BudgetLines        int
	ResumeLineageID    string
	ResumeInputLineage string
	SelectedOptions    []string
	Answer             string
	// Host is the agent that calls (e.g. "claude"); it names the native
	// subagents available for overflow.
	Host string

	// RequiredCapabilities are adapter capabilities the resolved provider must
	// support. They are validated before enqueueing and before executing; a
	// missing one fails with provider_capability_unavailable.
	RequiredCapabilities []string
}

// DelegateResult describes the outcome of a delegated run or queued job.
type DelegateResult struct {
	ResultCode             string                           `json:"result_code,omitempty"`
	NativeOverflow         *runner.NativeOverflowAssignment `json:"native_overflow,omitempty"`
	LineageID              string                           `json:"lineage_id"`
	StepID                 string                           `json:"step_id"`
	Role                   string                           `json:"role"`
	Provider               string                           `json:"provider"`
	Model                  string                           `json:"model"`
	Output                 string                           `json:"output"`
	TokensIn               int                              `json:"tokens_in,omitempty"`
	TokensOut              int                              `json:"tokens_out,omitempty"`
	CostUSD                float64                          `json:"cost_usd,omitempty"`
	State                  string                           `json:"state"`
	AwaitingReviewApproval bool                             `json:"awaiting_review_approval,omitempty"`
	ReviewPauseReason      string                           `json:"review_pause_reason,omitempty"`
	NeedsInput             bool                             `json:"needs_input,omitempty"`
	Question               string                           `json:"question,omitempty"`
	Options                []state.QuestionOption           `json:"options,omitempty"`
	MultiSelect            bool                             `json:"multi_select,omitempty"`
	Corrections            int                              `json:"corrections,omitempty"`
	ChangedLines           int                              `json:"changed_lines,omitempty"`
	BudgetLines            int                              `json:"budget_lines,omitempty"`
	EscalationReason       string                           `json:"escalation_reason,omitempty"`
	JobID                  string                           `json:"job_id,omitempty"`
	RunID                  string                           `json:"run_id,omitempty"`
	TicketID               string                           `json:"ticket_id,omitempty"`
	GroupID                string                           `json:"group_id,omitempty"`
	Priority               int                              `json:"priority,omitempty"`
	Notice                 string                           `json:"notice,omitempty"`
}

type DelegateInput = DelegateRequest
type DelegateOutput = DelegateResult
