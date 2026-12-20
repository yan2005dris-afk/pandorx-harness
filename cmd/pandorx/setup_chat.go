package main

import (
	"context"
	"fmt"

	chatsqlite "github.com/yan2005dris-afk/pandorx/internal/chat/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/chat/app/compact_context"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	"github.com/yan2005dris-afk/pandorx/internal/governance/app/manage_config"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	orchcli "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/cli"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// orchestratorRoleID is the id of the role that talks with the person.
const orchestratorRoleID = "orchestrator"

// setupOrchestrator answers the person with the provider of the Orchestrator
// role.
//
// The model and the capabilities are resolved on every turn: the person can
// change the role's model from the chat itself, and the next turn has to
// answer with the new one.
type setupOrchestrator struct {
	config       *manage_config.Service
	catalog      tui.Roles
	capabilities tui.Capabilities
	workspace    string
}

// Complete answers one conversational turn of the orchestrator.
func (o setupOrchestrator) Complete(ctx context.Context, req run_flow.ProviderRequest) (tui.OrchestratorTurn, error) {
	assignments, err := o.config.GetRoleAssignments(ctx)
	if err != nil {
		return tui.OrchestratorTurn{}, fmt.Errorf("read the role assignments: %w", err)
	}
	catalog, err := o.config.GetCombinedCatalog(ctx)
	if err != nil {
		return tui.OrchestratorTurn{}, fmt.Errorf("read the model catalog: %w", err)
	}
	model, found := lookupModel(catalog, assignments.OrchestratorModel)
	if !found {
		return tui.OrchestratorTurn{}, fmt.Errorf("the orchestrator role references unknown model %q", assignments.OrchestratorModel)
	}
	if !governance.RuntimeHasAdapter(model.Provider) {
		return tui.OrchestratorTurn{}, fmt.Errorf("the selected %s model %q has no run_flow adapter yet", model.Provider, model.ID)
	}
	providers, err := orchcli.BuildProviders(model.Provider+":"+orchestratorRoleID, o.config)
	if err != nil {
		return tui.OrchestratorTurn{}, fmt.Errorf("configure the orchestrator provider: %w", err)
	}
	if len(providers) == 0 {
		return tui.OrchestratorTurn{}, fmt.Errorf("no provider is configured for %q", model.Provider)
	}

	records, err := o.capabilityRecords(ctx)
	if err != nil {
		return tui.OrchestratorTurn{}, err
	}

	// What the provider can do is decided here, where the provider is
	// known: the chat does not know it, and the model must not be told it
	// can read the project when it cannot.
	readsWorkspace := false
	if reader, ok := providers[0].(run_flow.WorkspaceReader); ok {
		readsWorkspace = reader.ReadsWorkspace()
	}

	req.Provider = model.Provider
	req.Model = model.ID
	req.WorkspaceDir = o.workspace
	req.CapabilityRecords = &records
	req.Prompt = capabilitySentence(req.Prompt, readsWorkspace)
	// Resume or replay is decided once, by the declaration of the adapter
	// (ADR 0044 D8), also in the chat.
	path := run_flow.ChooseSessionPath(providers[0], req.SessionID, req.History)
	if path.SessionID != "" && req.StoredSession != nil {
		// A stored handle is verified against its owner, provider and
		// model before it is sent: a mismatch is a typed refusal, never
		// a silent new session (ADR 0048 D4).
		id, err := orchestration.ResolveProviderSession(req.SessionOwner,
			orchestration.ProviderRef{Provider: model.Provider, Model: model.ID}, req.StoredSession, true)
		if err != nil {
			return tui.OrchestratorTurn{}, err
		}
		path.SessionID = id
	}
	req.SessionID, req.History = path.SessionID, path.History

	resp, err := providers[0].Complete(ctx, req)
	if err != nil {
		return tui.OrchestratorTurn{}, err
	}
	return tui.OrchestratorTurn{
		Response: resp, Provider: model.Provider, Model: model.ID, Workspace: readsWorkspace,
	}, nil
}

// capabilitySentence tells the orchestrator what its provider can do.
//
// A provider that cannot read the project must not be left to answer from
// what it assumes the documentation says: that is how the orchestrator ended
// up explaining the roles of a project it had never read.
func capabilitySentence(prompt string, readsWorkspace bool) string {
	if readsWorkspace {
		return prompt + "\n\nTienes acceso al workspace: lee la documentación del proyecto antes de afirmar cómo funciona."
	}
	return prompt + "\n\nTu proveedor no puede leer los archivos del workspace: no afirmes qué dice la documentación del proyecto; decí qué no sabés y de qué fuente hablas."
}

// capabilityRecords are the skills and the MCP servers of the orchestrator
// role: what the provider materializes so the orchestrator can work on the
// project instead of talking about it.
func (o setupOrchestrator) capabilityRecords(ctx context.Context) (run_flow.CapabilityRecords, error) {
	profiles, err := o.catalog.List(ctx)
	if err != nil {
		return run_flow.CapabilityRecords{}, fmt.Errorf("read the role catalog: %w", err)
	}
	var profile governance.AgentProfile
	for _, candidate := range profiles {
		if candidate.ID == orchestratorRoleID {
			profile = candidate
			break
		}
	}
	if profile.ID == "" {
		return run_flow.CapabilityRecords{}, fmt.Errorf("the catalog holds no %q role", orchestratorRoleID)
	}
	skills, err := o.capabilities.ListSkills(ctx)
	if err != nil {
		return run_flow.CapabilityRecords{}, fmt.Errorf("read the skills: %w", err)
	}
	servers, err := o.capabilities.ListMCPServers(ctx)
	if err != nil {
		return run_flow.CapabilityRecords{}, fmt.Errorf("read the MCP servers: %w", err)
	}
	return run_flow.SelectCapabilityRecords(profile, skills, servers), nil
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
	err := c.withRepository(func(repo *chatsqlite.ChatRepositorySQLite) error {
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
	err := c.withRepository(func(repo *chatsqlite.ChatRepositorySQLite) error {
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
	err = c.withRepository(func(repo *chatsqlite.ChatRepositorySQLite) error {
		session, err = repo.GetProviderSession(ctx, sessionID)
		return err
	})
	return session, err
}

// SetProviderSession stores the identity of the orchestrator session.
func (c setupConversations) SetProviderSession(ctx context.Context, sessionID string, session *orchestration.ProviderSession) error {
	return c.withRepository(func(repo *chatsqlite.ChatRepositorySQLite) error {
		return repo.SetProviderSession(ctx, sessionID, session)
	})
}

// CloseProviderSession retires the active session of a conversation with a
// tombstone, so a dropped handle is never resumed (ADR 0048 D5).
func (c setupConversations) CloseProviderSession(ctx context.Context, sessionID string, cause orchestration.SessionCloseCause) error {
	return c.withRepository(func(repo *chatsqlite.ChatRepositorySQLite) error {
		return repo.CloseProviderSession(ctx, sessionID, cause)
	})
}

// SaveMessage persists one message of the conversation with the provenance of
// the turn that produced it.
func (c setupConversations) SaveMessage(ctx context.Context, sessionID string, msg tui.ChatMessage, turn tui.TurnProvenance) error {
	return c.withRepository(func(repo *chatsqlite.ChatRepositorySQLite) error {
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
	err := c.withRepository(func(repo *chatsqlite.ChatRepositorySQLite) error {
		stored, err := repo.ListMessages(ctx, sessionID, 0)
		if err != nil {
			return err
		}
		// The chat replays the effective view: a compaction artifact
		// replaces its range and never travels with it (ADR 0045 D4).
		for i, msg := range compact_context.EffectiveMessages(stored) {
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
func (c setupConversations) withRepository(fn func(*chatsqlite.ChatRepositorySQLite) error) error {
	sink, err := orchsqlite.Open(c.dbPath)
	if err != nil {
		return fmt.Errorf("open the store of the workspace: %w", err)
	}
	defer sink.Close()
	return fn(chatsqlite.NewChatRepositorySQLite(sink.DB()))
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
