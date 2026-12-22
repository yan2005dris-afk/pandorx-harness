package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/chat"
	"github.com/yan2005dris-afk/pandorx/internal/chat/turn"
	"github.com/yan2005dris-afk/pandorx/internal/config"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	ipcclient "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

type chatTestProvider struct {
	received runner.ProviderRequest
	response runner.ProviderResponse
	err      error
}

func (p *chatTestProvider) Name() string { return "fake" }

func (p *chatTestProvider) Complete(_ context.Context, req runner.ProviderRequest) (runner.ProviderResponse, error) {
	p.received = req
	return p.response, p.err
}

func (p *chatTestProvider) CountChangedLines(_, _ string) int { return 0 }

type chatTestCatalog struct{}

func (chatTestCatalog) List(context.Context) ([]capabilities.AgentProfile, error) {
	return []capabilities.AgentProfile{{ID: "orchestrator"}}, nil
}

func (chatTestCatalog) ListSkills(context.Context) ([]capabilities.Skill, error) { return nil, nil }

func (chatTestCatalog) ListMCPServers(context.Context) ([]capabilities.MCPServer, error) {
	return nil, nil
}

// newChatTestRuntime wires the runtime over a temp workspace and store.
func newChatTestRuntime(t *testing.T, answer runner.Provider) *chatRuntime {
	t.Helper()
	workspace := t.TempDir()
	store := config.NewConfigStoreFS(workspace)
	cfg := config.NewConfig()
	cfg.RoleAssignments = config.RoleAssignments{OrchestratorModel: "test-model"}
	cfg.CustomModels = []config.ModelCatalogEntry{{ID: "test-model", Provider: "claude", Agent: "claude"}}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("save the configuration: %v", err)
	}
	return &chatRuntime{
		workspace: workspace,
		dbPath:    filepath.Join(t.TempDir(), "workspace.db"),
		turn: turn.Service{
			Config: config.NewConfigService(nil, store), Roles: chatTestCatalog{},
			Capabilities: chatTestCatalog{}, Workspace: workspace,
			BuildProviders: func(string, *config.ConfigService) ([]runner.Provider, error) {
				return []runner.Provider{answer}, nil
			},
		},
	}
}

func chatTestSession(runtime *chatRuntime) *jobStdioSession {
	return &jobStdioSession{workspace: runtime.workspace, dbPath: runtime.dbPath, diagnostics: io.Discard, chat: runtime}
}

func chatTestRequest(t *testing.T, id string, params map[string]any) jobRPCRequest {
	t.Helper()
	params["protocol"], params["version"], params["request_id"] = "pandorx.job-subscription", 1, id
	if _, ok := params["type"]; !ok {
		params["type"] = "chat_send"
	}
	return jobRPCRequest{JSONRPC: "2.0", ID: json.RawMessage(`"` + id + `"`), IDText: id, Method: "chat/send", Params: mustJSON(t, params)}
}

func chatTestStored(t *testing.T, runtime *chatRuntime, conversationID string) ([]chat.ChatMessage, *orchestration.ProviderSession) {
	t.Helper()
	sink, err := runner.Open(runtime.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer sink.Close()
	repo := chat.NewChatRepositorySQLite(sink.DB())
	messages, err := repo.ListMessages(context.Background(), conversationID, 0)
	if err != nil {
		t.Fatal(err)
	}
	session, err := repo.GetProviderSession(context.Background(), conversationID)
	if err != nil {
		t.Fatal(err)
	}
	return messages, session
}

// TestStudioChatSendRunsTheTurnAndPersistsBothMessages proves the turn: the
// task conversation is resolved, both messages are stored and the next turn
// replays the thread.
func TestStudioChatSendRunsTheTurnAndPersistsBothMessages(t *testing.T) {
	answer := &chatTestProvider{response: runner.ProviderResponse{
		Output: "hola de vuelta", TokensIn: 3, TokensOut: 5, CostUSD: 0.01, DurationMs: 42, SessionID: "sess-1",
	}}
	runtime := newChatTestRuntime(t, answer)
	session := chatTestSession(runtime)

	result, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-1", map[string]any{
		"message": "hola", "task_id": "T1", "lineage_id": "L1",
	}))
	if rpcErr != nil {
		t.Fatalf("chat/send: %#v", rpcErr)
	}
	sent, ok := result.(ipcclient.ChatSendResult)
	if !ok {
		t.Fatalf("chat/send result = %#v, want a ChatSendResult", result)
	}
	conversationID := chat.ConversationID(runtime.workspace, chat.TaskScope("T1"))
	if sent.ConversationID != conversationID || sent.Message != "hola de vuelta" || sent.Provider != "claude" || sent.Model != "test-model" {
		t.Fatalf("chat/send result = %+v", sent)
	}
	if sent.TokensIn != 3 || sent.TokensOut != 5 || sent.CostUSD != 0.01 || sent.DurationMS != 42 || sent.SessionID != "sess-1" {
		t.Fatalf("chat/send provenance = %+v", sent)
	}
	owner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerChat, ID: conversationID}
	if !strings.Contains(answer.received.Prompt, "hola") || answer.received.SessionOwner != owner {
		t.Fatalf("provider request = %+v", answer.received)
	}
	if answer.received.SessionID != "" || len(answer.received.History) != 0 {
		t.Fatalf("first turn = session %q history %d, want no session and no history", answer.received.SessionID, len(answer.received.History))
	}

	messages, stored := chatTestStored(t, runtime, conversationID)
	if len(messages) != 2 || messages[0].Role != chat.ChatRoleUser || messages[0].Content != "hola" || messages[0].TaskID != "T1" {
		t.Fatalf("stored messages = %+v", messages)
	}
	assistant := messages[1]
	if assistant.Role != chat.ChatRoleAssistant || assistant.Content != "hola de vuelta" ||
		assistant.Provider != "claude" || assistant.Model != "test-model" || assistant.TokensOut != 5 || assistant.DurationMs != 42 {
		t.Fatalf("assistant message = %+v", assistant)
	}
	if stored == nil || stored.ID != "sess-1" {
		t.Fatalf("stored provider session = %+v, want sess-1", stored)
	}

	// The provider declares no session continuity: the history keeps the
	// thread on the next turn.
	answer.response = runner.ProviderResponse{Output: "otra vez", SessionID: "sess-1"}
	if _, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-2", map[string]any{"message": "sigue", "task_id": "T1"})); rpcErr != nil {
		t.Fatalf("second chat/send: %#v", rpcErr)
	}
	if len(answer.received.History) != 2 || answer.received.History[0].Content != "hola" || answer.received.History[1].Content != "hola de vuelta" {
		t.Fatalf("replayed history = %+v, want the two stored turns", answer.received.History)
	}
}

// TestStudioChatSendRejectsInvalidParams pins the validation of the request.
func TestStudioChatSendRejectsInvalidParams(t *testing.T) {
	session := chatTestSession(newChatTestRuntime(t, &chatTestProvider{}))
	for _, test := range []struct {
		name   string
		params map[string]any
		want   string
	}{
		{name: "type", params: map[string]any{"message": "hola", "type": "chat_cancel"}, want: "invalid_params"},
		{name: "empty message", params: map[string]any{"message": "  "}, want: "invalid_params"},
		{name: "oversized message", params: map[string]any{"message": strings.Repeat("x", studioChatMaxMessage+1)}, want: "invalid_params"},
		{name: "agent", params: map[string]any{"message": "hola", "agent": "planner"}, want: "agent_not_supported"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-invalid", test.params))
			if rpcErr == nil {
				t.Fatal("request was accepted")
			}
			if data, _ := rpcErr.Data.(map[string]string); data["code"] != test.want {
				t.Fatalf("error = %#v, want %q", rpcErr, test.want)
			}
		})
	}
}

// TestStudioChatSendReportsAFailedTurn proves the generic error: the provider
// detail stays in diagnostics and only the user turn is stored.
func TestStudioChatSendReportsAFailedTurn(t *testing.T) {
	runtime := newChatTestRuntime(t, &chatTestProvider{err: errors.New("provider down with secret")})
	_, rpcErr := chatTestSession(runtime).handle(context.Background(), chatTestRequest(t, "chat-fail", map[string]any{"message": "hola"}))
	if rpcErr == nil {
		t.Fatal("failed turn was accepted")
	}
	if data, _ := rpcErr.Data.(map[string]string); data["code"] != "chat_failed" {
		t.Fatalf("error = %#v, want chat_failed", rpcErr)
	}
	if strings.Contains(rpcErr.Message, "secret") {
		t.Fatalf("error leaked the provider detail: %#v", rpcErr)
	}
	messages, _ := chatTestStored(t, runtime, runtime.conversationID(""))
	if len(messages) != 1 || messages[0].Role != chat.ChatRoleUser {
		t.Fatalf("stored messages = %+v, want only the user turn", messages)
	}
}
