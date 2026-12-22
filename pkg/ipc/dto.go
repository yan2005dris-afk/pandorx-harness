package ipc

import (
	"fmt"
	"time"
)

// Read DTOs of Studio (docs/architecture/studio-contracts-a46.md): explicit
// projections, never internal structs. Field names and schemas are the
// contract A47 validates against the TypeScript client.

// Studio schemas of the read DTOs.
const (
	TaskListSchema            = "pandorx.studio.task_list/v1"
	TaskSummarySchema         = "pandorx.studio.task_summary/v1"
	TaskDetailSchema          = "pandorx.studio.task/v1"
	ConversationListSchema    = "pandorx.studio.conversation_list/v1"
	ConversationSummarySchema = "pandorx.studio.conversation_summary/v1"
)

// TaskFields is the task identity shared by the summary and the detail.
type TaskFields struct {
	ID            string    `json:"id"`
	Slug          string    `json:"slug"`
	Title         string    `json:"title"`
	Status        string    `json:"status"`
	Revision      int64     `json:"revision"`
	ChatSessionID string    `json:"chat_session_id,omitempty"`
	LineageID     string    `json:"lineage_id,omitempty"`
	ReviewVerdict string    `json:"review_verdict,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// TaskSummary is one task of the list.
type TaskSummary struct {
	Schema string `json:"schema"`
	TaskFields
}

// TaskSubtask is one bounded unit of a task.
type TaskSubtask struct {
	ID          string    `json:"id"`
	Seq         int       `json:"seq"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	JobID       string    `json:"job_id,omitempty"`
	StepID      string    `json:"step_id,omitempty"`
	Evidence    string    `json:"evidence,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// TaskDetail is one task with its plan and subtasks. PlanMarkdown is opaque
// text: the client never interprets it.
type TaskDetail struct {
	Schema string `json:"schema"`
	TaskFields
	PlanMarkdown string        `json:"plan_markdown,omitempty"`
	Subtasks     []TaskSubtask `json:"subtasks,omitempty"`
}

// TaskList is the list envelope.
type TaskList struct {
	Schema string        `json:"schema"`
	Tasks  []TaskSummary `json:"tasks"`
}

// Studio schemas of the Run and conversation reads.
const (
	RunSchema          = "pandorx.studio.run/v1"
	ConversationSchema = "pandorx.studio.conversation/v1"
	MessageSchema      = "pandorx.studio.message/v1"
)

// RunTask is the frozen task identity of a run.
type RunTask struct {
	Slug           string `json:"slug"`
	Representation string `json:"representation"`
	Revision       int    `json:"revision"`
	Status         string `json:"status"`
	PlanHash       string `json:"plan_hash"`
}

// RunAuthorization is the durable authorization that started the run.
type RunAuthorization struct {
	Basis      string `json:"basis"`
	ApprovalID string `json:"approval_id,omitempty"`
	Scope      string `json:"scope,omitempty"`
	Source     string `json:"source,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// RunReferences links the run to the lineage and step that execute it.
type RunReferences struct {
	LineageID string `json:"lineage_id,omitempty"`
	StepID    string `json:"step_id,omitempty"`
}

// Run is the read contract of one ExecutionRun. The idempotency key and the
// request hash stay internal: they are deduplication, not identity.
type Run struct {
	Schema        string           `json:"schema"`
	ID            string           `json:"id"`
	Task          RunTask          `json:"task"`
	Authorization RunAuthorization `json:"authorization"`
	References    RunReferences    `json:"references"`
	State         string           `json:"state"`
	Generation    int64            `json:"generation"`
	CreatedAt     time.Time        `json:"created_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
}

// RunAuthorizationRequest asks the broker to authorize and dispatch one run of
// a task revision. The broker owns the database, the frozen revision, the
// durable approval, the delegation policy and the execution role: the caller
// only names the task and an optional idempotency key.
type RunAuthorizationRequest struct {
	TaskSlug  string `json:"task_slug"`
	Task      string `json:"task,omitempty"`
	CommandID string `json:"command_id,omitempty"`
}

// TaskMutationRequest is one board write: create a task or move it to another
// column. ExpectedRevision is the revision the client read before writing; 0
// means no explicit precondition.
type TaskMutationRequest struct {
	Slug             string `json:"slug"`
	Title            string `json:"title,omitempty"`
	Status           string `json:"status,omitempty"`
	ExpectedRevision int64  `json:"expected_revision,omitempty"`
}

// MessageCompaction is the artifact that replaces a range of turns.
type MessageCompaction struct {
	Replaces     []string `json:"replaces"`
	SourceHashes []string `json:"source_hashes,omitempty"`
	TokensBefore int      `json:"tokens_before"`
	TokensAfter  int      `json:"tokens_after"`
	Budget       int      `json:"budget"`
	Threshold    int      `json:"threshold"`
}

// Message is the read contract of one conversation turn.
type Message struct {
	Schema         string             `json:"schema"`
	ID             string             `json:"id"`
	ConversationID string             `json:"conversation_id"`
	Role           string             `json:"role"`
	Content        string             `json:"content"`
	Formal         bool               `json:"formal,omitempty"`
	TaskID         string             `json:"task_id,omitempty"`
	LineageID      string             `json:"lineage_id,omitempty"`
	Provider       string             `json:"provider,omitempty"`
	Model          string             `json:"model,omitempty"`
	TokensIn       int                `json:"tokens_in,omitempty"`
	TokensOut      int                `json:"tokens_out,omitempty"`
	CostUSD        float64            `json:"cost_usd,omitempty"`
	DurationMS     int64              `json:"duration_ms,omitempty"`
	Compaction     *MessageCompaction `json:"compaction,omitempty"`
	CreatedAt      time.Time          `json:"created_at"`
}

// Conversation is one conversation with its newest messages. WorkspaceDir is
// never part of the contract.
type Conversation struct {
	Schema       string    `json:"schema"`
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id,omitempty"`
	LineageID    string    `json:"lineage_id,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	MessageCount int       `json:"message_count"`
	Messages     []Message `json:"messages"`
}

// ConversationSummary is one stored conversation without its messages:
// identity, scope, last update and size. No provider handle or workspace path
// crosses the contract.
type ConversationSummary struct {
	Schema       string    `json:"schema"`
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id,omitempty"`
	LineageID    string    `json:"lineage_id,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	MessageCount int       `json:"message_count"`
}

// ConversationList is the envelope of the stored conversations, newest first.
type ConversationList struct {
	Schema        string                `json:"schema"`
	Conversations []ConversationSummary `json:"conversations"`
}

// ChatSendRequest is one message a Studio client sends to a conversation. The
// broker resolves it from ConversationID or from the task scope of TaskID.
type ChatSendRequest struct {
	ConversationID string `json:"conversation_id,omitempty"`
	TaskID         string `json:"task_id,omitempty"`
	LineageID      string `json:"lineage_id,omitempty"`
	Agent          string `json:"agent,omitempty"`
	Message        string `json:"message"`
}

// ChatSendResult is the whole answer of one chat turn with its provenance.
// SessionID is empty when the provider keeps no session.
type ChatSendResult struct {
	ConversationID string  `json:"conversation_id"`
	Message        string  `json:"message"`
	Provider       string  `json:"provider,omitempty"`
	Model          string  `json:"model,omitempty"`
	TokensIn       int     `json:"tokens_in,omitempty"`
	TokensOut      int     `json:"tokens_out,omitempty"`
	CostUSD        float64 `json:"cost_usd,omitempty"`
	DurationMS     int64   `json:"duration_ms,omitempty"`
	SessionID      string  `json:"session_id,omitempty"`
}

// ChatAccepted is the broker's acceptance of one chat turn: the reply of
// chat/send before the answer streams.
type ChatAccepted struct {
	RequestID      string `json:"request_id"`
	ConversationID string `json:"conversation_id"`
}

// ChatDelta is one incremental fragment of a streaming answer.
type ChatDelta struct {
	RequestID      string `json:"request_id"`
	ConversationID string `json:"conversation_id"`
	Delta          string `json:"delta"`
}

// ChatDone is the final answer of one chat turn with its provenance.
type ChatDone struct {
	RequestID string `json:"request_id"`
	ChatSendResult
}

// ChatError is the typed failure of one chat turn. It never carries provider
// details or credentials.
type ChatError struct {
	RequestID      string `json:"request_id"`
	ConversationID string `json:"conversation_id"`
	Code           string `json:"code"`
	Message        string `json:"message"`
}

// ChatCancelResult is the answer to chat/cancel.
type ChatCancelResult struct {
	Cancelled bool `json:"cancelled"`
}

// ChatFailure is the typed error a chat turn reported through chat/error.
type ChatFailure struct {
	RequestID string
	Code      string
	Message   string
}

// Error names the code and the message.
func (e *ChatFailure) Error() string {
	return fmt.Sprintf("ipc: chat error (%s): %s", e.Code, e.Message)
}
