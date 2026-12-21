package jobs

import "github.com/yan2005dris-afk/pandorx/internal/state"

import (
	"fmt"
	"time"
)

// DelegateJobState is the lifecycle state of a queued delegation job.
// It is intentionally distinct from the lineage state machine
// (internal/state): that machine describes correction stages,
// not the life of an enqueued job. Terminal execution states
// (approved/escalated) live on the lineage, not here.
type DelegateJobState string

const (
	DelegateJobQueued                 DelegateJobState = "queued"
	DelegateJobRunning                DelegateJobState = "running"
	DelegateJobCancelling             DelegateJobState = "cancelling"
	DelegateJobCancelled              DelegateJobState = "cancelled"
	DelegateJobNeedsInput             DelegateJobState = "needs_input"
	DelegateJobAwaitingReviewApproval DelegateJobState = "awaiting_review_approval"
	DelegateJobDone                   DelegateJobState = "done"
	DelegateJobFailed                 DelegateJobState = "failed"
	DelegateJobExpired                DelegateJobState = "expired"
	DelegateJobSkipped                DelegateJobState = "skipped"
)

// Terminal reports whether s is a terminal Job state: the Job will not run
// again, so nothing it owned can resume from it.
func (s DelegateJobState) Terminal() bool {
	switch s {
	case DelegateJobDone, DelegateJobFailed, DelegateJobCancelled, DelegateJobExpired, DelegateJobSkipped:
		return true
	}
	return false
}

// DelegateJob is the pure type representing a queued delegation job.
// It lives in the delegation_jobs table and survives client death.
type DelegateJob struct {
	// HumanAnswerPending marks a queued Job whose last queue entry is an
	// applied human answer that no claim consumed yet. The queue TTL never
	// expires it; only an explicit cancellation discards it.
	HumanAnswerPending bool `db:"human_answer_pending" json:"-"`
	// ResumedFromAnswer is the pre-claim snapshot of HumanAnswerPending,
	// read from the selected row before the claim CAS consumes it. It is
	// never persisted.
	ResumedFromAnswer bool `db:"-" json:"-"`
	// ResultCode identifies a classified provider failure.
	ResultCode string `db:"result_code" json:"result_code,omitempty"`
	// CancelReason is the sanitized motive recorded when a human cancels the
	// job: a fixed code plus optional free text. It is never copied into the
	// durable event feed.
	CancelReason string `db:"cancel_reason" json:"cancel_reason,omitempty"`

	// RetryCount is the number of retries durably scheduled, independent of
	// attempt_number and lease_generation. MaxAttempts includes the initial run.
	RetryCount    int       `db:"retry_count" json:"retry_count,omitempty"`
	MaxAttempts   int       `db:"max_attempts" json:"max_attempts,omitempty"`
	NextAttemptAt time.Time `db:"next_attempt_at" json:"next_attempt_at,omitempty"`
	LastErrorCode string    `db:"last_error_code" json:"last_error_code,omitempty"`

	// Priority orders queued jobs at claim time: higher values are claimed
	// first and equal values keep the FIFO seq order. It is durable and
	// survives retries and resumes.
	Priority int `db:"priority" json:"priority,omitempty"`

	// BudgetLines is the correction-budget cap resolved at enqueue (0 = no
	// cap). It is durable and part of the request fingerprint.
	BudgetLines int `db:"budget_lines" json:"budget_lines,omitempty"`

	// ExecutionTimeoutMS is the per-attempt execution budget in milliseconds
	// resolved at enqueue (0 = no timeout). It is durable and part of the
	// request fingerprint; queue wait, backoff and human pauses do not consume
	// it.
	ExecutionTimeoutMS int64 `db:"execution_timeout_ms" json:"execution_timeout_ms,omitempty"`

	// MaxTokens, MaxCostUSD and MaxTurns are the durable execution budget
	// resolved at enqueue (0 = no cap). They belong to the Job, not to an
	// attempt: a retry neither resets nor duplicates them. They are part of
	// the request fingerprint.
	MaxTokens  int     `db:"max_tokens" json:"max_tokens,omitempty"`
	MaxCostUSD float64 `db:"max_cost_usd" json:"max_cost_usd,omitempty"`
	MaxTurns   int     `db:"max_turns" json:"max_turns,omitempty"`

	// GroupID associates this job with a resumable group wait.
	GroupID string `db:"group_id" json:"group_id,omitempty"`

	// AuthorizePRReview is set only when creating a group and explicitly
	// authorizing automatic reviews of published pull requests.
	AuthorizePRReview *bool `db:"-" json:"-"`

	// ID is the unique identifier of the job.
	ID string `db:"id" jsonschema:"the unique identifier of the job"`

	// Seq is the sequence number of the ticket this job comes from.
	Seq int `db:"seq" jsonschema:"the sequence number of the ticket this job comes from"`

	// Role is the role that should run this work.
	Role string `db:"role" jsonschema:"the role that should run this work"`

	// Provider is the provider (runtime) that should run this work.
	Provider string `db:"provider" jsonschema:"the provider (runtime) that should run this work"`

	// Model is the model that should run this work.
	Model string `db:"model" jsonschema:"the model that should run this work"`

	// Task is the natural-language description of the work to do.
	Task string `db:"task" jsonschema:"the natural-language description of the work to do"`

	Phase string `db:"phase" json:"phase,omitempty"`

	// TicketID is the identifier of the ticket of the work log this work comes from.
	TicketID string `db:"ticket_id" jsonschema:"the identifier of the ticket of the work log this work comes from"`

	// BaseBranch is the origin branch used to create the ticket worktree.
	BaseBranch string `db:"base_branch" json:"base_branch,omitempty"`

	// Resume allows a worker to reuse the existing ticket branch and worktree.
	Resume bool `db:"resume" json:"resume,omitempty"`

	// Skills is the optional list of specific skill IDs to inject into the delegated agent.
	Skills []string `db:"skills" jsonschema:"the optional list of skill IDs to inject into the delegated agent"`

	// RequiredCapabilities are the adapter capabilities the resolved provider
	// must support. They are validated before enqueueing and before running;
	// a missing one fails the job with provider_capability_unavailable.
	RequiredCapabilities []string `db:"required_capabilities" json:"required_capabilities,omitempty"`

	// RequireReviewApproval distinguishes explicit auto-review from the default pause.
	RequireReviewApproval *bool `db:"require_review_approval" json:"require_review_approval,omitempty"`

	// IdempotencyKey is the optional client-supplied key ensuring duplicate submissions find the existing job.
	IdempotencyKey string `db:"idempotency_key" jsonschema:"the client-supplied idempotency key"`

	// RequestHash is the canonical fingerprint of the effective request
	// configuration. It distinguishes requests that share a task text but
	// differ in provider, model, skills, phase or execution options.
	RequestHash string `db:"request_hash" json:"request_hash,omitempty"`

	// State is the current state of the job.
	State string `db:"state" jsonschema:"the current state of the job: queued, running, cancelling, cancelled, needs_input, awaiting_review_approval, done, failed, expired, skipped"`

	// Question is the structured question recorded when the job transitions to needs_input.
	HasInputCheckpoint bool                   `json:"-"`
	Question           string                 `db:"question" jsonschema:"the pending question requiring user decision"`
	Options            []state.QuestionOption `json:"options,omitempty"`
	MultiSelect        bool                   `json:"multi_select,omitempty"`

	// UserAnswer is the human response supplied to resume a job paused in needs_input.
	UserAnswer string `db:"user_answer" jsonschema:"the user response provided to answer the question"`

	// CheckpointID is the immutable identity of the current input pause
	// (job, step and canonical question hash). A new pause replaces it.
	CheckpointID string `db:"checkpoint_id" json:"checkpoint_id,omitempty"`

	// AnswerCommandID is the command that answered the pause. It makes a
	// retry return the recorded outcome instead of resuming twice.
	AnswerCommandID string `db:"answer_command_id" json:"answer_command_id,omitempty"`

	// AnsweredBy and AnsweredAt attribute the applied answer command to the
	// OS account and surface that ran it.
	AnsweredBy string    `db:"answered_by" json:"answered_by,omitempty"`
	AnsweredAt time.Time `db:"answered_at" json:"answered_at,omitempty"`

	// LineageID is the identifier of the lineage this job was executed in (when executed).
	LineageID string `db:"lineage_id" jsonschema:"the identifier of the lineage this job was executed in"`

	// StepID is the identifier of the step that did the work (when executed).
	StepID string `db:"step_id" jsonschema:"the identifier of the step that did the work"`

	// Output is what the worker produced, after corrections (when executed).
	Output string `db:"output" jsonschema:"what the worker produced after corrections"`

	// Error is the error that caused the job to fail (when executed).
	Error string `db:"error" jsonschema:"the error that caused the job to fail"`

	// CreatedAt is when the job was enqueued.
	CreatedAt time.Time `db:"created_at" jsonschema:"when the job was enqueued"`

	// QueuedAt is when the job last entered the queue (enqueue or resume).
	QueuedAt time.Time `db:"queued_at" json:"queued_at,omitempty"`

	// StartedAt is when the current execution started (last claim).
	StartedAt time.Time `db:"started_at" json:"started_at,omitempty"`

	// HeartbeatAt is the last successful heartbeat of the current lease.
	HeartbeatAt time.Time `db:"heartbeat_at" json:"heartbeat_at,omitempty"`

	// ClaimedBy is the identifier of the worker that claimed this job (when running).
	ClaimedBy string `db:"claimed_by" jsonschema:"the identifier of the worker that claimed this job"`

	// LeaseGeneration is the monotonic fencing token of the current lease. It
	// is incremented by every claim; a worker holding a stale generation can no
	// longer write to the job.
	LeaseGeneration int64 `db:"lease_generation" json:"lease_generation,omitempty"`

	// AttemptID identifies the durable attempt created by the current successful claim.
	AttemptID string `db:"-" json:"attempt_id,omitempty" jsonschema:"the opaque identity of the current accepted claim attempt"`

	// LeaseExpiresAt is when the lease on this job expires (when running).
	LeaseExpiresAt time.Time `db:"lease_expires_at" jsonschema:"when the lease on this job expires"`

	// FinishedAt is when the job finished (terminal state).
	FinishedAt time.Time `db:"finished_at" jsonschema:"when the job finished in a terminal state"`
}

// SchemaDelegateJob is the JSON schema ID for DelegateJob.
const SchemaDelegateJob = "DelegateJob"

// Delegate job priority bounds. Higher values are claimed first; zero keeps
// the historical FIFO behavior.
const (
	DelegateJobPriorityMin = -100
	DelegateJobPriorityMax = 100
)

// ValidateDelegateJobPriority rejects priorities outside the durable range.
func ValidateDelegateJobPriority(priority int) error {
	if priority < DelegateJobPriorityMin || priority > DelegateJobPriorityMax {
		return fmt.Errorf("delegate job priority %d is outside [%d, %d]", priority, DelegateJobPriorityMin, DelegateJobPriorityMax)
	}
	return nil
}

// ReviewApprovalRequired applies the MCP default to jobs written before this option existed.
func (j DelegateJob) ReviewApprovalRequired() bool {
	return j.RequireReviewApproval == nil || *j.RequireReviewApproval
}

// Execution timeout bounds. The default is a conservative policy value: it
// leaves headroom over the lease and the longest observed job while still
// bounding a true hang. Zero disables the timeout.
const (
	DefaultExecutionTimeout = 60 * time.Minute
	MaxExecutionTimeout     = 7 * 24 * time.Hour
)

// ExecutionTimeout returns the durable per-attempt budget as a duration.
func (j DelegateJob) ExecutionTimeout() time.Duration {
	return time.Duration(j.ExecutionTimeoutMS) * time.Millisecond
}

// ExecutionBudget returns the durable execution budget of the job. A legacy
// row without the columns reads as the zero budget (all limits disabled).
func (j DelegateJob) ExecutionBudget() state.ExecutionBudget {
	return state.ExecutionBudget{MaxTokens: j.MaxTokens, MaxCostUSD: j.MaxCostUSD, MaxTurns: j.MaxTurns}
}

// ValidateExecutionTimeout rejects negative or over-maximum budgets in
// milliseconds. Zero is valid and means the timeout is disabled.
func ValidateExecutionTimeout(ms int64) error {
	if ms < 0 || time.Duration(ms)*time.Millisecond > MaxExecutionTimeout {
		return fmt.Errorf("delegate job execution timeout %dms is outside [0, %s]", ms, MaxExecutionTimeout)
	}
	return nil
}
