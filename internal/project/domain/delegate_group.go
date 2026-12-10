package domain

import "time"

const (
	GroupEventJobState    = "job_state"
	GroupEventPRPublished = "pr_published"
)

// DelegateJobGroup records group-wide behavior that must survive process restarts.
type DelegateJobGroup struct {
	ID                string    `json:"id"`
	AuthorizePRReview bool      `json:"authorize_pr_review"`
	CreatedAt         time.Time `json:"created_at"`
}

// SchemaDelegateJobGroup is the JSON schema ID for DelegateJobGroup.
const SchemaDelegateJobGroup = "DelegateJobGroup"

// DelegateJobGroupEvent is an ordered, durable change in a delegation group.
type DelegateJobGroupEvent struct {
	Cursor     int64     `json:"cursor"`
	GroupID    string    `json:"group_id"`
	Kind       string    `json:"kind"`
	JobID      string    `json:"job_id,omitempty"`
	TicketID   string    `json:"ticket_id,omitempty"`
	State      string    `json:"state,omitempty"`
	LineageID  string    `json:"lineage_id,omitempty"`
	Repository string    `json:"repository,omitempty"`
	PRNumber   int       `json:"pr_number,omitempty"`
	PRSHA      string    `json:"pr_sha,omitempty"`
	PRURL      string    `json:"pr_url,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// SchemaDelegateJobGroupEvent is the JSON schema ID for DelegateJobGroupEvent.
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
