// Package ipc is the client side of the Pandorx job-subscription protocol
// over a local socket or named pipe (docs/architecture/job-subscription-local-ipc-v1.md).
// It reads the durable event feed of one Job and never opens the workspace
// database.
package ipc

import "encoding/json"

// MaxFrame is the largest newline-delimited frame the protocol accepts.
const MaxFrame = 1 << 20

// RPCRequest is one JSON-RPC request frame.
type RPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	IDText  string          `json:"-"`
}

// RPCError is the error member of a response.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// RPCResponse is one JSON-RPC response frame.
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCNotification is one JSON-RPC notification frame.
type RPCNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

// ProtocolParams is the subscribe request of the protocol.
type ProtocolParams struct {
	Protocol    string          `json:"protocol"`
	Version     int             `json:"version"`
	Type        string          `json:"type"`
	RequestID   string          `json:"request_id"`
	JobID       string          `json:"job_id"`
	AfterCursor json.RawMessage `json:"after_cursor"`
	Answer      string          `json:"answer"`
	Selections  []string        `json:"selections"`
	// TaskSlug, Status, Title and ExpectedRevision scope the Studio board
	// mutations: the task identity, its column, its title and the revision the
	// client read before writing (0 means no precondition).
	TaskSlug         string `json:"task_slug,omitempty"`
	Status           string `json:"status,omitempty"`
	Title            string `json:"title,omitempty"`
	ExpectedRevision int64  `json:"expected_revision,omitempty"`
	RunID            string `json:"run_id,omitempty"`
	ConversationID   string `json:"conversation_id,omitempty"`
	// TaskID, LineageID, Agent and Message scope one chat turn: the task
	// conversation it belongs to (or the general thread), the role that
	// answers and what the person wrote.
	TaskID    string `json:"task_id,omitempty"`
	LineageID string `json:"lineage_id,omitempty"`
	Agent     string `json:"agent,omitempty"`
	Message   string `json:"message,omitempty"`
	// Task and CommandID describe a run authorization: the optional work text
	// and the caller's idempotency key. The execution role is derived by the
	// broker from the board phase, never declared by the client.
	Task      string `json:"task,omitempty"`
	CommandID string `json:"command_id,omitempty"`
	// Decision, Feedback and ExpectedReviewRevision describe a review
	// decision: the verdict, the human feedback and the review revision the
	// client read before deciding.
	Decision               string `json:"decision,omitempty"`
	Feedback               string `json:"feedback,omitempty"`
	ExpectedReviewRevision int    `json:"expected_review_revision,omitempty"`
}

// SubscriptionAccepted is the broker's acceptance of a subscription.
type SubscriptionAccepted struct {
	Protocol       string `json:"protocol"`
	Version        int    `json:"version"`
	Type           string `json:"type"`
	RequestID      string `json:"request_id"`
	SubscriptionID string `json:"subscription_id"`
	JobID          string `json:"job_id"`
	AfterCursor    int64  `json:"after_cursor"`
}

// The code moved from cmd/pandorx keeps the names it had there; these aliases
// are what the client reads, and the exported types above are the contract.
type (
	jobRPCRequest           = RPCRequest
	jobRPCError             = RPCError
	jobRPCResponse          = RPCResponse
	jobRPCNotification      = RPCNotification
	jobProtocolParams       = ProtocolParams
	jobSubscriptionAccepted = SubscriptionAccepted
)

// Protocol is the subscription protocol name.
const Protocol = "pandorx.job-subscription"

// jobStdioMaxFrame is the historical name of MaxFrame.
const jobStdioMaxFrame = MaxFrame
