package send_message

import (
	"context"

	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// FlowRunner is the port the chat service uses to invoke the existing
// run_flow runtime. Wiring it through an interface keeps the chat
// service free of run_flow internals and lets tests substitute a fake.
type FlowRunner interface {
	Run(ctx context.Context, req run_flow.RunFlowRequest) (*run_flow.RunFlowResult, error)
}

// ChatRepository defines the storage operations required for sending and listing messages.
type ChatRepository interface {
	// SaveMessage persists a chat message in an existing session. The
	// implementation fills zero CreatedAt / Schema values before storage and
	// never creates the session: the caller ensures it first. TaskID and
	// LineageID are persisted only when the caller set them.
	SaveMessage(ctx context.Context, msg *chat.ChatMessage) error

	// ListMessages returns up to limit messages from the given session in a
	// stable ascending conversation order (the per-session sequence assigned
	// by SaveMessage, with a (created_at, id) fallback for rows stored by an
	// older binary). If limit <= 0, all messages are returned; otherwise the
	// newest limit messages are returned, oldest first.
	ListMessages(ctx context.Context, sessionID string, limit int) ([]chat.ChatMessage, error)

	// ReplaceRange persists the compaction artifact that replaces a range in
	// the replay view. It never deletes the original turns: ListMessages
	// keeps returning them and the projection that hides them is
	// compact_context.EffectiveMessages.
	ReplaceRange(ctx context.Context, artifact *chat.ChatMessage) error

	// GetSession returns the ChatSession with the given ID, or (nil, nil)
	// if no such session exists. Used to resolve workspace directory when omitted.
	GetSession(ctx context.Context, sessionID string) (*chat.ChatSession, error)
}
