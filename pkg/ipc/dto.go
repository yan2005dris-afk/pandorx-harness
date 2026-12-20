package ipc

import "time"

// Read DTOs of Studio (docs/architecture/studio-contracts-a46.md): explicit
// projections, never internal structs. Field names and schemas are the
// contract A47 validates against the TypeScript client.

// Studio schemas of the read DTOs.
const (
	TaskListSchema    = "pandorx.studio.task_list/v1"
	TaskSummarySchema = "pandorx.studio.task_summary/v1"
	TaskDetailSchema  = "pandorx.studio.task/v1"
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
