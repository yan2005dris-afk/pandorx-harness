package ipc

import (
	"context"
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

// handleStudioChat serves chat/send: one synchronous turn of the orchestrator
// over a conversation, with both messages persisted. The conversation is the
// given one, or the one of the task scope; the empty scope is the general
// thread (ADR 0041 D1).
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
			return nil, s.chatFailure("the chat runtime", err)
		}
		runtime, s.chat = built, built
	}

	taskID, lineageID := strings.TrimSpace(params.TaskID), strings.TrimSpace(params.LineageID)
	conversationID := strings.TrimSpace(params.ConversationID)
	if conversationID == "" {
		conversationID = runtime.conversationID(taskID)
	}
	ctx, cancel := context.WithTimeout(ctx, studioChatTurnTimeout)
	defer cancel()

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
	userMessage, err := chatMessage(conversationID, chat.ChatRoleUser, message, taskID, lineageID)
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
	})
	if err != nil {
		return nil, s.chatFailure("the chat turn", err)
	}

	assistant, err := chatMessage(conversationID, chat.ChatRoleAssistant, answer.Response.Output, taskID, lineageID)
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

	return ipcclient.ChatSendResult{
		ConversationID: conversationID, Message: answer.Response.Output,
		Provider: answer.Provider, Model: answer.Model,
		TokensIn: answer.Response.TokensIn, TokensOut: answer.Response.TokensOut,
		CostUSD: answer.Response.CostUSD, DurationMS: answer.Response.DurationMs,
		SessionID: answeredID,
	}, nil
}

// studioChatPrompt is the instruction the orchestrator reads in every turn: the
// same one the terminal sends, so a turn does not change with its surface.
func studioChatPrompt(input string) string {
	return fmt.Sprintf("Eres el Orquestador de pandorx. Conversas con la persona y coordinas; el Planner prepara el plan, el Implementer ejecuta solo tras aprobación explícita y el Reviewer revisa. El Verifier de sandbox es una evaluación externa, no un rol del producto. Si el usuario plantea una idea, ayúdalo a madurarla y, cuando esté lista, pídele que la formalice como 'REQ-XX: <pedido>'.\n\nMensaje del usuario: %s", input)
}

func chatMessage(sessionID string, role chat.ChatRole, content, taskID, lineageID string) (*chat.ChatMessage, error) {
	id, err := chat.NewChatMessageID()
	if err != nil {
		return nil, fmt.Errorf("the id of the message: %w", err)
	}
	return &chat.ChatMessage{
		ID: id, SessionID: sessionID, Role: role, Content: content,
		TaskID: taskID, LineageID: lineageID, CreatedAt: time.Now().UTC(),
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

// chatFailure reports a chat error without secrets.
func (s *jobStdioSession) chatFailure(operation string, err error) *jobRPCError {
	s.chatWarning(operation, err)
	return rpcError(-32000, "chat failed", "chat_failed")
}

func (s *jobStdioSession) chatWarning(operation string, err error) {
	if s.diagnostics != nil {
		_, _ = fmt.Fprintf(s.diagnostics, "pandorx job stdio: %s failed: %v\n", operation, err)
	}
}
