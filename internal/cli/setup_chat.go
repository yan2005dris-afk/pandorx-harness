package cli

import (
	"context"
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/chat"
	"github.com/yan2005dris-afk/pandorx/internal/chat/turn"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/tui"
)

// setupOrchestrator adapts the conversational turn service to the TUI.
//
// The service owns the resolution of the role, the model and the
// capabilities; this adapter only maps the types of the surface, so the
// terminal and Studio run the same turn.
type setupOrchestrator struct {
	service turn.Service
}

// Complete answers one conversational turn of the orchestrator.
func (o setupOrchestrator) Complete(ctx context.Context, req runner.ProviderRequest) (tui.OrchestratorTurn, error) {
	result, err := o.service.Complete(ctx, turn.Request{
		Prompt:        req.Prompt,
		History:       req.History,
		SessionID:     req.SessionID,
		StoredSession: req.StoredSession,
		SessionOwner:  req.SessionOwner,
	})
	if err != nil {
		return tui.OrchestratorTurn{}, err
	}
	return tui.OrchestratorTurn{
		Response: result.Response, Provider: result.Provider, Model: result.Model,
		Workspace: result.ReadsWorkspace,
	}, nil
}

// setupConversations persists the conversation of the chat in the store of
// the workspace.
//
// A conversation is identified by (workspace, scope): the empty scope is the
// general thread, whose id derives from the workspace alone, and a task scope
// derives its own id so the threads never mix (ADR 0041 D1). The task session
// is created lazily, when a task becomes active, and the general thread is
// never renamed or rewritten (D2). The store is opened per call and closed
// right away, like every other adapter of the setup.
type setupConversations struct {
	dbPath    string
	workspace string
}

// SessionID returns the conversation of a scope and opens it when it does not
// exist yet.
func (c setupConversations) SessionID(ctx context.Context, scope tui.ConversationScope) (string, error) {
	id := c.sessionID(scope)
	err := c.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		return repo.EnsureSession(ctx, &chat.ChatSession{
			ID: id, WorkspaceDir: c.workspace,
			TaskID: scope.TaskID, LineageID: scope.LineageID,
		})
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// Scopes returns the task conversations already stored for the workspace,
// with their session ids, most recently updated first. The general thread is
// not listed: opening the chat always resolves it, and reading a stored scope
// must not touch its session.
func (c setupConversations) Scopes(ctx context.Context) ([]tui.StoredConversation, error) {
	var scopes []tui.StoredConversation
	err := c.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		sessions, err := repo.ListSessions(ctx)
		if err != nil {
			return err
		}
		for _, session := range sessions {
			if session.TaskID == "" {
				continue
			}
			scopes = append(scopes, tui.StoredConversation{
				Scope:     tui.ConversationScope{TaskID: session.TaskID, LineageID: session.LineageID},
				SessionID: session.ID,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return scopes, nil
}

// ProviderSession returns the identity of the orchestrator session of the
// conversation. A legacy handle is returned with only its id: its owner is
// unknown until a successful turn adopts it.
func (c setupConversations) ProviderSession(ctx context.Context, sessionID string) (session *orchestration.ProviderSession, err error) {
	err = c.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		session, err = repo.GetProviderSession(ctx, sessionID)
		return err
	})
	return session, err
}

// SetProviderSession stores the identity of the orchestrator session.
func (c setupConversations) SetProviderSession(ctx context.Context, sessionID string, session *orchestration.ProviderSession) error {
	return c.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		return repo.SetProviderSession(ctx, sessionID, session)
	})
}

// CloseProviderSession retires the active session of a conversation with a
// tombstone, so a dropped handle is never resumed (ADR 0048 D5).
func (c setupConversations) CloseProviderSession(ctx context.Context, sessionID string, cause orchestration.SessionCloseCause) error {
	return c.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		return repo.CloseProviderSession(ctx, sessionID, cause)
	})
}

// SaveMessage persists one message of the conversation with the provenance of
// the turn that produced it.
func (c setupConversations) SaveMessage(ctx context.Context, sessionID string, msg tui.ChatMessage, turn tui.TurnProvenance) error {
	return c.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		id, err := chat.NewChatMessageID()
		if err != nil {
			return fmt.Errorf("the id of the message: %w", err)
		}
		role := chat.ChatRole(msg.Role)
		if !role.IsValid() {
			role = chat.ChatRoleUser
		}
		return repo.SaveMessage(ctx, &chat.ChatMessage{
			ID: id, SessionID: sessionID, Role: role, Content: msg.Content,
			TaskID: msg.TaskID, LineageID: msg.LineageID, Formal: msg.Formal,
			Provider: turn.Provider, Model: turn.Model,
			TokensIn: turn.TokensIn, TokensOut: turn.TokensOut,
			CostUSD: turn.CostUSD, DurationMs: turn.DurationMs,
		})
	})
}

// Messages returns the conversation of a session, in order: it is what the
// chat shows when it opens again.
func (c setupConversations) Messages(ctx context.Context, sessionID string) ([]tui.ChatMessage, error) {
	var messages []tui.ChatMessage
	err := c.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		stored, err := repo.ListMessages(ctx, sessionID, 0)
		if err != nil {
			return err
		}
		// The chat replays the effective view: a compaction artifact
		// replaces its range and never travels with it (ADR 0045 D4).
		for i, msg := range chat.EffectiveMessages(stored) {
			messages = append(messages, tui.ChatMessage{
				ID: msg.ID, Sequence: i + 1, Role: string(msg.Role), Content: msg.Content,
				TaskID: msg.TaskID, LineageID: msg.LineageID, Formal: msg.Formal,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return messages, nil
}

// withRepository opens the store of the workspace, hands the repository to
// the call and closes the store right away.
func (c setupConversations) withRepository(fn func(*chat.ChatRepositorySQLite) error) error {
	sink, err := runner.Open(c.dbPath)
	if err != nil {
		return fmt.Errorf("open the store of the workspace: %w", err)
	}
	defer sink.Close()
	return fn(chat.NewChatRepositorySQLite(sink.DB()))
}

// sessionID is the conversation of a scope: the same workspace and scope
// always find the same conversation.
func (c setupConversations) sessionID(scope tui.ConversationScope) string {
	return chat.ConversationID(c.workspace, conversationScope(scope))
}

// conversationScope is the opaque scope key of a chat conversation. A scope
// without a task is the general thread, even when a lineage is known: the
// lineage alone does not open a task conversation (ADR 0041 D1).
func conversationScope(scope tui.ConversationScope) string {
	if scope.TaskID == "" {
		return ""
	}
	return chat.TaskScope(scope.TaskID)
}

// workspaceChatSessionID is the conversation identity of the general thread of
// a workspace. The chat that persists messages and the flow that binds a
// pending proposal derive it the same way, so a proposal is found by the
// conversation that produced it.
func workspaceChatSessionID(workspace string) string {
	return chat.ConversationID(workspace, "")
}
