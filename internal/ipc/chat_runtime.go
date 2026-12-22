package ipc

import (
	"context"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/chat"
	"github.com/yan2005dris-afk/pandorx/internal/chat/turn"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/provider/registry"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// chatRuntime is the conversational runtime of the broker: the turn service of
// the orchestrator and the conversation store of the workspace.
type chatRuntime struct {
	workspace string
	dbPath    string
	turn      turn.Service
}

func newChatRuntime(workspace, dbPath string) (*chatRuntime, error) {
	machine, err := config.NewMachineConfigStoreFS("")
	if err != nil {
		return nil, fmt.Errorf("the configuration of the machine: %w", err)
	}
	cfg := config.NewConfigService(machine, config.NewConfigStoreFS(workspace))
	return &chatRuntime{
		workspace: workspace,
		dbPath:    dbPath,
		turn: turn.Service{
			Config: cfg, Roles: chatCatalog{}, Capabilities: chatCatalog{},
			Workspace: workspace,
			BuildProviders: func(name string, cfg *config.ConfigService) ([]runner.Provider, error) {
				id, _, _ := strings.Cut(name, ":")
				p, err := registry.BuildOne(id, cfg)
				if err != nil {
					return nil, err
				}
				return []runner.Provider{p}, nil
			},
		},
	}, nil
}

// chatCatalog reads the global catalog of the machine per call: a catalog held
// open is a catalog no other pandorx process can open.
type chatCatalog struct {
	home string
}

func (c chatCatalog) List(ctx context.Context) ([]capabilities.AgentProfile, error) {
	return runner.NewGlobalCatalogReader(c.home).ListAgentProfiles(ctx)
}

func (c chatCatalog) ListSkills(ctx context.Context) ([]capabilities.Skill, error) {
	var out []capabilities.Skill
	err := withCapabilityService(c.home, func(service *capabilities.CapabilityService) (err error) {
		out, err = service.ListSkills(ctx)
		return err
	})
	return out, err
}

func (c chatCatalog) ListMCPServers(ctx context.Context) ([]capabilities.MCPServer, error) {
	var out []capabilities.MCPServer
	err := withCapabilityService(c.home, func(service *capabilities.CapabilityService) (err error) {
		out, err = service.ListMCPServers(ctx)
		return err
	})
	return out, err
}

// withCapabilityService runs fn with the catalog of the machine open, and
// closes it right away.
func withCapabilityService(home string, fn func(*capabilities.CapabilityService) error) error {
	sink, err := runner.OpenGlobalCatalog(home)
	if err != nil {
		return err
	}
	defer sink.Close()
	service, err := capabilities.NewCapabilityService(sink)
	if err != nil {
		return err
	}
	return fn(service)
}

// conversationID is the conversation of a task; the empty task is the general
// thread of the workspace (ADR 0041 D1).
func (r *chatRuntime) conversationID(taskID string) string {
	return chat.ConversationID(r.workspace, chat.TaskScope(taskID))
}

// ensureConversation creates the conversation of a scope or touches it.
func (r *chatRuntime) ensureConversation(ctx context.Context, id, taskID, lineageID string) error {
	return r.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		return repo.EnsureSession(ctx, &chat.ChatSession{ID: id, WorkspaceDir: r.workspace, TaskID: taskID, LineageID: lineageID})
	})
}

// messages returns the newest turns of a conversation, bounded, in order.
func (r *chatRuntime) messages(ctx context.Context, id string, limit int) ([]chat.ChatMessage, error) {
	var out []chat.ChatMessage
	err := r.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		stored, err := repo.ListMessages(ctx, id, limit)
		if err != nil {
			return err
		}
		out = chat.EffectiveMessages(stored)
		return nil
	})
	return out, err
}

func (r *chatRuntime) saveMessage(ctx context.Context, message *chat.ChatMessage) error {
	return r.withRepository(func(repo *chat.ChatRepositorySQLite) error { return repo.SaveMessage(ctx, message) })
}

func (r *chatRuntime) providerSession(ctx context.Context, id string) (*orchestration.ProviderSession, error) {
	var session *orchestration.ProviderSession
	err := r.withRepository(func(repo *chat.ChatRepositorySQLite) error {
		var err error
		session, err = repo.GetProviderSession(ctx, id)
		return err
	})
	return session, err
}

func (r *chatRuntime) setProviderSession(ctx context.Context, id string, session *orchestration.ProviderSession) error {
	return r.withRepository(func(repo *chat.ChatRepositorySQLite) error { return repo.SetProviderSession(ctx, id, session) })
}

// closeProviderSession retires the active session with a tombstone (ADR 0048
// D5).
func (r *chatRuntime) closeProviderSession(ctx context.Context, id string, cause orchestration.SessionCloseCause) error {
	return r.withRepository(func(repo *chat.ChatRepositorySQLite) error { return repo.CloseProviderSession(ctx, id, cause) })
}

// withRepository opens the store of the workspace, runs fn and closes it.
func (r *chatRuntime) withRepository(fn func(*chat.ChatRepositorySQLite) error) error {
	sink, err := runner.Open(r.dbPath)
	if err != nil {
		return fmt.Errorf("open the store of the workspace: %w", err)
	}
	defer sink.Close()
	return fn(chat.NewChatRepositorySQLite(sink.DB()))
}
