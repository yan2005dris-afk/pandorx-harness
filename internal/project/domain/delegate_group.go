package domain

import "time"

const (
	GroupEventJobState    = "job_state"
	GroupEventPRPublished = "pr_published"

	JobEventActorSystem          = "system"
	JobEventActorWorker          = "worker"
	JobEventActorHuman           = "human"
	JobEventActorChildCheckpoint = "child_checkpoint"
	JobEventActorAdmin           = "admin"
	JobEventActorLegacy          = "legacy"

	JobEventCauseCreated                   = "created"
	JobEventCauseClaimed                   = "claimed"
	JobEventCauseLeaseRecovered            = "lease_recovered"
	JobEventCauseLeaseExpiredIndeterminate = "lease_expired_indeterminate"
	JobEventCauseCompleted                 = "completed"
	JobEventCauseWorkerFailed              = "worker_failed"
	JobEventCauseProviderFailed            = "provider_failed"
	JobEventCauseProviderCooldownSet       = "provider_cooldown_set"
	JobEventCauseRetryScheduled            = "retry_scheduled"
	JobEventCauseQueueExpired              = "queue_expired"
	JobEventCauseClaimedExpired            = "claimed_expired"
	JobEventCauseSkipped                   = "skipped"
	JobEventCauseNeedsInput                = "needs_input"
	JobEventCauseAwaitingReview            = "awaiting_review"
	JobEventCauseExecutionTimeout          = "execution_timeout"
	JobEventCauseHumanAnswer               = "human_answer"
	JobEventCauseChildCheckpoint           = "child_checkpoint"
	JobEventCauseSuspendedJobResolved      = "suspended_job_resolved"
	JobEventCauseLegacyGroupState          = "legacy_group_state"
)

const (
	JobEventCauseCancellationRequested     = "cancellation_requested"
	JobEventCauseCancellationConfirmed     = "cancellation_confirmed"
	JobEventCauseCancellationReconciled    = "cancellation_reconciled"
	JobEventCauseCancellationIndeterminate = "cancellation_indeterminate"
)

// DelegateJobGroup records group-wide behavior that must survive process restarts.
type DelegateJobGroup struct {
	ID                string    `json:"id"`
	AuthorizePRReview bool      `json:"authorize_pr_review"`
	CreatedAt         time.Time `json:"created_at"`
}

// SchemaDelegateJobGroup is the JSON schema ID for DelegateJobGroup.
const SchemaDelegateJobGroup = "DelegateJobGroup"

// DelegateJobEvent is an ordered, durable lifecycle event for a job or group.
// GroupID is empty for jobs that are not associated with a delegation group.
type DelegateJobEvent struct {
	Cursor          int64     `json:"cursor"`
	GroupID         string    `json:"group_id,omitempty"`
	Kind            string    `json:"kind"`
	JobID           string    `json:"job_id,omitempty"`
	TicketID        string    `json:"ticket_id,omitempty"`
	FromState       string    `json:"from_state,omitempty"`
	State           string    `json:"state,omitempty"`
	LineageID       string    `json:"lineage_id,omitempty"`
	Actor           string    `json:"actor,omitempty"`
	CauseCode       string    `json:"cause_code,omitempty"`
	LeaseGeneration int64     `json:"lease_generation,omitempty"`
	Repository      string    `json:"repository,omitempty"`
	PRNumber        int       `json:"pr_number,omitempty"`
	PRSHA           string    `json:"pr_sha,omitempty"`
	PRURL           string    `json:"pr_url,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	// Detail is the bounded, sanitized JSON audit payload of a scheduling
	// decision (Retry-After, delay, cap, jitter); it never carries provider text.
	Detail string `json:"detail,omitempty"`
}

// DelegateJobGroupEvent is kept as an alias for existing group event callers.
type DelegateJobGroupEvent = DelegateJobEvent

// SchemaDelegateJobEvent is the JSON schema ID for DelegateJobEvent.
const SchemaDelegateJobEvent = "DelegateJobEvent"

// SchemaDelegateJobGroupEvent is retained for compatibility with group callers.
const SchemaDelegateJobGroupEvent = "DelegateJobGroupEvent"

// PRPublishedEvent is the trusted event payload received after a PR is opened.
type PRPublishedEvent struct {
	GroupID    string `json:"group_id"`
	Repository string `json:"repository"`
	Number     int    `json:"number"`
	SHA        string `json:"sha"`
	URL        string `json:"url,omitempty"`
}

// SchemaPRPublishedEvent is the JSON schema ID for PRPublishedEvent.
const SchemaPRPublishedEvent = "PRPublishedEvent"
