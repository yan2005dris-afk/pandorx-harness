package ipc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/chat"
	"github.com/yan2005dris-afk/pandorx/internal/chat/turn"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	ipcclient "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

const (
	// studioChatAgent is the only agent answered in this version.
	studioChatAgent        = "orchestrator"
	studioChatMaxMessage   = 32 << 10
	studioChatHistoryLimit = 50
	studioChatTurnTimeout  = 2 * time.Minute
)

// errDuplicateRequest marks a resent frame whose turn already ran: the
// conversation already holds a message with its request id.
var errDuplicateRequest = errors.New("chat: the request was already processed")

// activeChatTurn is the one chat turn running on a connection: its request id
// correlates the notifications and its cancel stops it.
type activeChatTurn struct {
	requestID      string
	conversationID string
	cancel         context.CancelFunc
}

// handleStudioChat accepts chat/send: one turn of the orchestrator over a
// conversation, run in the background so the answer streams. The conversation
// is the given one, or the one of the task scope; the empty scope is the
// general thread (ADR 0041 D1). The reply is the acceptance, not the answer:
// the turn reports itself as chat/delta, chat/done or chat/error.
func (s *jobStdioSession) handleStudioChat(ctx context.Context, params jobProtocolParams) (any, *jobRPCError) {
	if params.Type != "chat_send" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	agent := strings.TrimSpace(params.Agent)
	if agent == "" {
		agent = studioChatAgent
	}
	if agent != studioChatAgent {
		return nil, rpcError(-32602, "agent not supported", "agent_not_supported")
	}
	message := params.Message
	if strings.TrimSpace(message) == "" || len(message) > studioChatMaxMessage {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	runtime := s.chat
	if runtime == nil {
		built, err := newChatRuntime(s.workspace, s.dbPath)
		if err != nil {
			s.chatWarning("the chat runtime", err)
			return nil, rpcError(-32000, "chat failed", "chat_failed")
		}
		runtime, s.chat = built, built
	}

	taskID, lineageID := strings.TrimSpace(params.TaskID), strings.TrimSpace(params.LineageID)
	conversationID := strings.TrimSpace(params.ConversationID)
	if conversationID == "" {
		conversationID = runtime.conversationID(taskID)
	}
	// The turn derives from the server context: closing the server cancels it.
	ctx, cancel := context.WithTimeout(ctx, studioChatTurnTimeout)
	active := &activeChatTurn{requestID: params.RequestID, conversationID: conversationID, cancel: cancel}
	s.chatMu.Lock()
	if s.chatTurn != nil {
		s.chatMu.Unlock()
		cancel()
		return nil, rpcError(-32001, "a chat turn is already running", "chat_busy")
	}
	s.chatTurn = active
	s.chatMu.Unlock()
	go s.runStudioChat(ctx, active, runtime, params, taskID, lineageID)
	return ipcclient.ChatAccepted{RequestID: params.RequestID, ConversationID: conversationID}, nil
}

// handleStudioChatCancel stops the active turn of the connection when the given
// request id names it, or any active turn when none is given.
func (s *jobStdioSession) handleStudioChatCancel(_ context.Context, params jobProtocolParams) (any, *jobRPCError) {
	if params.Type != "chat_cancel" {
		return nil, rpcError(-32602, "invalid params", "invalid_params")
	}
	s.chatMu.Lock()
	active := s.chatTurn
	matched := active != nil && (params.RequestID == "" || active.requestID == params.RequestID)
	if matched {
		active.cancel()
	}
	s.chatMu.Unlock()
	if !matched {
		return nil, rpcError(-32001, "no chat turn is running", "not_running")
	}
	return ipcclient.ChatCancelResult{Cancelled: true}, nil
}

// runStudioChat executes an accepted turn and reports it: deltas while it
// streams, then done or error. The active turn is cleared when it ends,
// whatever the outcome.
func (s *jobStdioSession) runStudioChat(ctx context.Context, active *activeChatTurn, runtime *chatRuntime, params jobProtocolParams, taskID, lineageID string) {
	defer func() {
		active.cancel()
		s.releaseChatTurn(active)
	}()
	// The broker's idle read timeout would end the connection while the turn
	// runs: keep extending it until the turn ends.
	stopKeepAlive := s.keepReadAlive()
	defer stopKeepAlive()
	result, err := s.completeStudioChat(ctx, active, runtime, params, taskID, lineageID)
	// The turn is over before its outcome is reported: a cancel that arrives
	// after the notification must find no active turn.
	s.releaseChatTurn(active)
	if err != nil {
		code, message := chatErrorCode(err, ctx.Err())
		if notifyErr := s.notifyChat("chat/error", ipcclient.ChatError{
			RequestID: active.requestID, ConversationID: active.conversationID, Code: code, Message: message,
		}); notifyErr != nil {
			s.chatWarning("report the chat error", notifyErr)
		}
		return
	}
	if notifyErr := s.notifyChat("chat/done", ipcclient.ChatDone{RequestID: active.requestID, ChatSendResult: *result}); notifyErr != nil {
		s.chatWarning("report the chat answer", notifyErr)
	}
}

// releaseChatTurn clears the active turn if it is still the given one. It
// does not cancel it: the turn has already finished.
func (s *jobStdioSession) releaseChatTurn(active *activeChatTurn) {
	s.chatMu.Lock()
	if s.chatTurn == active {
		s.chatTurn = nil
	}
	s.chatMu.Unlock()
}

// completeStudioChat runs one turn over the conversation, persisting both
// messages and the provider session, and returns the answer with its
// provenance.
func (s *jobStdioSession) completeStudioChat(ctx context.Context, active *activeChatTurn, runtime *chatRuntime, params jobProtocolParams, taskID, lineageID string) (*ipcclient.ChatSendResult, error) {
	conversationID, message := active.conversationID, params.Message
	if err := runtime.ensureConversation(ctx, conversationID, taskID, lineageID); err != nil {
		return nil, s.chatFailure("the conversation", err)
	}
	stored, err := runtime.providerSession(ctx, conversationID)
	if err != nil {
		return nil, s.chatFailure("the provider session", err)
	}
	history, err := runtime.messages(ctx, conversationID, studioChatHistoryLimit)
	if err != nil {
		return nil, s.chatFailure("the history", err)
	}
	// A resent frame must not run its turn again nor store its message twice:
	// the request id already identifies a turn of this conversation.
	if params.RequestID != "" {
		for _, prior := range history {
			if prior.RequestID == params.RequestID {
				return nil, errDuplicateRequest
			}
		}
	}
	userMessage, err := chatMessage(conversationID, chat.ChatRoleUser, message, taskID, lineageID, params.RequestID)
	if err != nil {
		return nil, s.chatFailure("the user message", err)
	}
	if err := runtime.saveMessage(ctx, userMessage); err != nil {
		return nil, s.chatFailure("the user message", err)
	}

	sessionID := ""
	if stored != nil {
		sessionID = stored.ID
	}
	owner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: conversationID}
	answer, err := runtime.turn.Complete(ctx, turn.Request{
		Prompt: studioChatPrompt(message), History: chatHistory(history),
		SessionID: sessionID, StoredSession: stored, SessionOwner: owner,
		OnDelta: func(delta string) {
			if notifyErr := s.notifyChat("chat/delta", ipcclient.ChatDelta{
				RequestID: active.requestID, ConversationID: conversationID, Delta: delta,
			}); notifyErr != nil {
				// A delta that cannot be delivered ends the turn: the
				// consumer must not take a partial answer as whole.
				active.cancel()
			}
		},
	})
	if err != nil {
		return nil, s.chatFailure("the chat turn", err)
	}

	assistant, err := chatMessage(conversationID, chat.ChatRoleAssistant, answer.Response.Output, taskID, lineageID, params.RequestID)
	if err != nil {
		return nil, s.chatFailure("the assistant message", err)
	}
	assistant.Provider, assistant.Model = answer.Provider, answer.Model
	assistant.TokensIn, assistant.TokensOut = answer.Response.TokensIn, answer.Response.TokensOut
	assistant.CostUSD, assistant.DurationMs = answer.Response.CostUSD, answer.Response.DurationMs
	if err := runtime.saveMessage(ctx, assistant); err != nil {
		return nil, s.chatFailure("the assistant message", err)
	}

	// The answered session is adopted or verified; another id replaces the
	// stored one, closing the old handle first (ADR 0048 D2-D5).
	answeredID := answer.Response.SessionID
	identity := stored
	if stored != nil && stored.ID != answeredID {
		if err := runtime.closeProviderSession(ctx, conversationID, orchestration.SessionCloseReplaced); err != nil {
			s.chatWarning("close the previous session", err)
		} else {
			identity, sessionID = nil, ""
		}
	}
	if answeredID == "" {
		identity = nil
	} else if identity == nil || identity.ID == answeredID {
		adopted, err := orchestration.AdoptProviderSession(identity, sessionID, answeredID, owner, answer.Provider, answer.Model, time.Now().UTC())
		if err != nil {
			s.chatWarning("adopt the session", err)
		} else {
			identity = adopted
		}
	}
	if identity != stored {
		if err := runtime.setProviderSession(ctx, conversationID, identity); err != nil {
			s.chatWarning("save the session", err)
		}
	}

	return &ipcclient.ChatSendResult{
		ConversationID: conversationID, Message: answer.Response.Output,
		Provider: answer.Provider, Model: answer.Model,
		TokensIn: answer.Response.TokensIn, TokensOut: answer.Response.TokensOut,
		CostUSD: answer.Response.CostUSD, DurationMS: answer.Response.DurationMs,
		SessionID: answeredID,
	}, nil
}

// notifyChat writes one chat notification; the writer serializes it with the
// responses and the job events of the connection.
func (s *jobStdioSession) notifyChat(method string, params any) error {
	if s.writer == nil {
		return nil
	}
	return s.writer.write(jobRPCNotification{JSONRPC: "2.0", Method: method, Params: params})
}

// studioChatPrompt is the instruction the orchestrator reads in every turn: the
// same one the terminal sends, so a turn does not change with its surface.
func studioChatPrompt(input string) string {
	return fmt.Sprintf("Eres el Orquestador de pandorx. Conversas con la persona y coordinas; el Planner prepara el plan, el Implementer ejecuta solo tras aprobación explícita y el Reviewer revisa. El Verifier de sandbox es una evaluación externa, no un rol del producto. Si el usuario plantea una idea, ayúdalo a madurarla y, cuando esté lista, pídele que la formalice como 'REQ-XX: <pedido>'.\n\nMensaje del usuario: %s", input)
}

func chatMessage(sessionID string, role chat.ChatRole, content, taskID, lineageID, requestID string) (*chat.ChatMessage, error) {
	id, err := chat.NewChatMessageID()
	if err != nil {
		return nil, fmt.Errorf("the id of the message: %w", err)
	}
	return &chat.ChatMessage{
		ID: id, SessionID: sessionID, Role: role, Content: content,
		TaskID: taskID, LineageID: lineageID, RequestID: requestID, CreatedAt: time.Now().UTC(),
	}, nil
}

// chatHistory is the replay the provider reads, with the persisted id, role and
// order of every turn.
func chatHistory(messages []chat.ChatMessage) []runner.Turn {
	turns := make([]runner.Turn, 0, len(messages))
	for i, message := range messages {
		role := string(message.Role)
		if role == "" {
			role = "user"
		}
		turns = append(turns, runner.Turn{ID: message.ID, Role: role, Content: message.Content, Sequence: i + 1, Formal: message.Formal})
	}
	return turns
}

// chatFailure records a chat error without secrets and returns the cause.
// chatKeepAlive is how often an active turn extends the connection deadline.
const chatKeepAlive = 10 * time.Second

// keepReadAlive extends the read deadline of the connection while a turn runs
// and stops with the returned function.
func (s *jobStdioSession) keepReadAlive() func() {
	if s.readDeadline == nil {
		return func() {}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(chatKeepAlive)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				_ = s.readDeadline(time.Now().Add(chatKeepAlive))
			}
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}

// chatErrorCode classifies a failed turn into a stable code the UI can
// explain. The message is fixed text: the error itself (which may name
// handles or endpoints) only reaches the diagnostics.
func chatErrorCode(err, ctxErr error) (string, string) {
	if errors.Is(ctxErr, context.Canceled) || errors.Is(err, context.Canceled) {
		return "cancelled", "cancelled"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", "the turn exceeded its time limit"
	}
	if errors.Is(err, errDuplicateRequest) {
		return "duplicate_request", "a turn for this request was already processed"
	}
	switch {
	case errors.Is(err, orchestration.ErrSessionForeign):
		return "session_conflict", "the conversation holds a provider session of another provider or model"
	case errors.Is(err, orchestration.ErrSessionExpired):
		return "session_expired", "the provider no longer knows the session"
	case errors.Is(err, orchestration.ErrSessionClosed):
		return "session_closed", "the provider session is closed"
	case errors.Is(err, orchestration.ErrSessionUnavailable):
		return "session_unavailable", "the provider session is temporarily unavailable"
	}
	return "chat_failed", "chat failed"
}

func (s *jobStdioSession) chatFailure(operation string, err error) error {
	s.chatWarning(operation, err)
	return err
}

func (s *jobStdioSession) chatWarning(operation string, err error) {
	if s.diagnostics != nil {
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: %s failed: %v\n", operation, err)
	}
}
