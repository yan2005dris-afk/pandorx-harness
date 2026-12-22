package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	deltas   []string
	calls    int
}

func (p *chatTestProvider) Name() string { return "fake" }

func (p *chatTestProvider) Complete(_ context.Context, req runner.ProviderRequest) (runner.ProviderResponse, error) {
	p.calls++
	p.received = req
	return p.response, p.err
}

func (p *chatTestProvider) CompleteStream(_ context.Context, req runner.ProviderRequest, onDelta func(string) error) (runner.ProviderResponse, error) {
	p.calls++
	p.received = req
	for _, delta := range p.deltas {
		if err := onDelta(delta); err != nil {
			return runner.ProviderResponse{}, err
		}
	}
	return p.response, p.err
}

func (p *chatTestProvider) CountChangedLines(_, _ string) int { return 0 }

// blockingChatProvider waits for the turn context and has no streaming port.
type blockingChatProvider struct{ started chan struct{} }

func (p *blockingChatProvider) Name() string { return "fake" }

func (p *blockingChatProvider) CountChangedLines(_, _ string) int { return 0 }

func (p *blockingChatProvider) Complete(ctx context.Context, _ runner.ProviderRequest) (runner.ProviderResponse, error) {
	p.started <- struct{}{}
	<-ctx.Done()
	return runner.ProviderResponse{}, ctx.Err()
}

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

// chatTestSink collects the notifications of a session, one frame per write.
type chatTestSink struct{ frames chan map[string]any }

func newChatTestSink() *chatTestSink { return &chatTestSink{frames: make(chan map[string]any, 64)} }

func (s *chatTestSink) Write(data []byte) (int, error) {
	var frame map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(data), &frame); err != nil {
		return 0, err
	}
	s.frames <- frame
	return len(data), nil
}

// wait returns the params of the next notification with the given method.
func (s *chatTestSink) wait(t *testing.T, method string) map[string]any {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case frame := <-s.frames:
			if frame["method"] == method {
				return frame["params"].(map[string]any)
			}
		case <-timeout:
			t.Fatalf("notification %q was not written", method)
			return nil
		}
	}
}

func chatTestSession(runtime *chatRuntime) (*jobStdioSession, *chatTestSink) {
	sink := newChatTestSink()
	return &jobStdioSession{
		workspace: runtime.workspace, dbPath: runtime.dbPath, diagnostics: io.Discard,
		chat: runtime, writer: &jobStdioWriter{out: sink},
	}, sink
}

func chatTestRequest(t *testing.T, id string, params map[string]any) jobRPCRequest {
	t.Helper()
	params["protocol"], params["version"], params["request_id"] = "pandorx.job-subscription", 1, id
	if _, ok := params["type"]; !ok {
		params["type"] = "chat_send"
	}
	return jobRPCRequest{JSONRPC: "2.0", ID: json.RawMessage(`"` + id + `"`), IDText: id, Method: "chat/send", Params: mustJSON(t, params)}
}

// chatTestCancelRequest asks to cancel the turn id: the frame and the turn
// share the request id.
func chatTestCancelRequest(t *testing.T, id string) jobRPCRequest {
	t.Helper()
	return jobRPCRequest{JSONRPC: "2.0", ID: json.RawMessage(`"` + id + `"`), IDText: id, Method: "chat/cancel",
		Params: mustJSON(t, map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "chat_cancel", "request_id": id})}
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
	answer := &chatTestProvider{deltas: []string{"hola ", "de vuelta"}, response: runner.ProviderResponse{
		Output: "hola de vuelta", TokensIn: 3, TokensOut: 5, CostUSD: 0.01, DurationMs: 42, SessionID: "sess-1",
	}}
	runtime := newChatTestRuntime(t, answer)
	session, sink := chatTestSession(runtime)

	result, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-1", map[string]any{
		"message": "hola", "task_id": "T1", "lineage_id": "L1",
	}))
	if rpcErr != nil {
		t.Fatalf("chat/send: %#v", rpcErr)
	}
	accepted, ok := result.(ipcclient.ChatAccepted)
	if !ok {
		t.Fatalf("chat/send result = %#v, want a ChatAccepted", result)
	}
	conversationID := chat.ConversationID(runtime.workspace, chat.TaskScope("T1"))
	if accepted.RequestID != "chat-1" || accepted.ConversationID != conversationID {
		t.Fatalf("chat/send result = %+v", accepted)
	}
	for _, want := range []string{"hola ", "de vuelta"} {
		if delta := sink.wait(t, "chat/delta"); delta["delta"] != want || delta["conversation_id"] != conversationID {
			t.Fatalf("delta = %#v, want %q", delta, want)
		}
	}
	done := sink.wait(t, "chat/done")
	if done["message"] != "hola de vuelta" || done["provider"] != "claude" || done["model"] != "test-model" ||
		done["tokens_in"] != float64(3) || done["tokens_out"] != float64(5) || done["cost_usd"] != 0.01 ||
		done["duration_ms"] != float64(42) || done["session_id"] != "sess-1" {
		t.Fatalf("chat/done = %#v", done)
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
	sink.wait(t, "chat/done")
	if len(answer.received.History) != 2 || answer.received.History[0].Content != "hola" || answer.received.History[1].Content != "hola de vuelta" {
		t.Fatalf("replayed history = %+v, want the two stored turns", answer.received.History)
	}
}

// TestStudioChatResentRequestRunsTheTurnOnce proves the idempotency: the same
// frame resent after a lost answer is refused and stored once, while another
// request id runs its own turn.
func TestStudioChatResentRequestRunsTheTurnOnce(t *testing.T) {
	answer := &chatTestProvider{response: runner.ProviderResponse{Output: "hola de vuelta"}}
	runtime := newChatTestRuntime(t, answer)
	session, sink := chatTestSession(runtime)
	// The notification is written before the turn clears: wait for the idle
	// session so the next send is not refused as busy.
	waitIdle := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			session.chatMu.Lock()
			idle := session.chatTurn == nil
			session.chatMu.Unlock()
			if idle {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the chat turn did not finish")
			}
			time.Sleep(time.Millisecond)
		}
	}

	if _, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-1", map[string]any{"message": "hola"})); rpcErr != nil {
		t.Fatalf("chat/send: %#v", rpcErr)
	}
	sink.wait(t, "chat/done")
	waitIdle()

	// The client resends the very same frame after losing the answer.
	if _, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-1", map[string]any{"message": "hola"})); rpcErr != nil {
		t.Fatalf("resent chat/send was not accepted: %#v", rpcErr)
	}
	duplicate := sink.wait(t, "chat/error")
	if duplicate["code"] != "duplicate_request" || duplicate["message"] != "a turn for this request was already processed" {
		t.Fatalf("chat/error = %#v, want duplicate_request", duplicate)
	}
	waitIdle()
	if answer.calls != 1 {
		t.Fatalf("provider calls = %d, want the turn to run once", answer.calls)
	}
	conversationID := runtime.conversationID("")
	messages, _ := chatTestStored(t, runtime, conversationID)
	if len(messages) != 2 || messages[0].Role != chat.ChatRoleUser || messages[0].RequestID != "chat-1" || messages[1].RequestID != "chat-1" {
		t.Fatalf("stored messages = %+v, want one user turn and its answer", messages)
	}

	// A new request id is a new turn.
	if _, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-2", map[string]any{"message": "sigue"})); rpcErr != nil {
		t.Fatalf("second chat/send: %#v", rpcErr)
	}
	sink.wait(t, "chat/done")
	waitIdle()
	if answer.calls != 2 {
		t.Fatalf("provider calls = %d, want the second turn to run", answer.calls)
	}
	messages, _ = chatTestStored(t, runtime, conversationID)
	users := 0
	for _, message := range messages {
		if message.Role == chat.ChatRoleUser {
			users++
		}
	}
	if len(messages) != 4 || users != 2 {
		t.Fatalf("stored messages = %+v, want two user turns", messages)
	}
}

// TestStudioChatSendRejectsInvalidParams pins the validation of the request.
func TestStudioChatSendRejectsInvalidParams(t *testing.T) {
	session, _ := chatTestSession(newChatTestRuntime(t, &chatTestProvider{}))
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
	session, sink := chatTestSession(runtime)
	if _, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-fail", map[string]any{"message": "hola"})); rpcErr != nil {
		t.Fatalf("chat/send was not accepted: %#v", rpcErr)
	}
	failed := sink.wait(t, "chat/error")
	if failed["code"] != "chat_failed" || failed["request_id"] != "chat-fail" {
		t.Fatalf("chat/error = %#v, want chat_failed", failed)
	}
	if message, _ := failed["message"].(string); strings.Contains(message, "secret") {
		t.Fatalf("chat/error leaked the provider detail: %#v", failed)
	}
	messages, _ := chatTestStored(t, runtime, runtime.conversationID(""))
	if len(messages) != 1 || messages[0].Role != chat.ChatRoleUser {
		t.Fatalf("stored messages = %+v, want only the user turn", messages)
	}
}

// TestStudioChatRejectsASecondTurnAndClosesWithTheServer proves one turn per
// connection, and that closing the server context cancels the running one.
func TestStudioChatRejectsASecondTurnAndClosesWithTheServer(t *testing.T) {
	provider := &blockingChatProvider{started: make(chan struct{}, 1)}
	session, sink := chatTestSession(newChatTestRuntime(t, provider))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if _, rpcErr := session.handle(ctx, chatTestRequest(t, "chat-1", map[string]any{"message": "hola"})); rpcErr != nil {
		t.Fatalf("first chat/send: %#v", rpcErr)
	}
	<-provider.started
	_, rpcErr := session.handle(ctx, chatTestRequest(t, "chat-2", map[string]any{"message": "otra"}))
	if rpcErr == nil {
		t.Fatal("second turn was accepted while the first was running")
	}
	if data, _ := rpcErr.Data.(map[string]string); data["code"] != "chat_busy" {
		t.Fatalf("second turn error = %#v, want chat_busy", rpcErr)
	}
	cancel()
	if params := sink.wait(t, "chat/error"); params["code"] != "cancelled" {
		t.Fatalf("chat/error after close = %#v, want cancelled", params)
	}
}

// TestStudioChatCancelStopsTheTurn proves the explicit cancellation, that the
// turn is then cleared, and that cancelling without a turn is refused.
func TestStudioChatCancelStopsTheTurn(t *testing.T) {
	provider := &blockingChatProvider{started: make(chan struct{}, 1)}
	session, sink := chatTestSession(newChatTestRuntime(t, provider))

	if _, rpcErr := session.handle(context.Background(), chatTestRequest(t, "chat-1", map[string]any{"message": "hola"})); rpcErr != nil {
		t.Fatalf("chat/send: %#v", rpcErr)
	}
	<-provider.started
	result, rpcErr := session.handle(context.Background(), chatTestCancelRequest(t, "chat-1"))
	if rpcErr != nil {
		t.Fatalf("chat/cancel: %#v", rpcErr)
	}
	if cancelled, ok := result.(ipcclient.ChatCancelResult); !ok || !cancelled.Cancelled {
		t.Fatalf("chat/cancel result = %#v, want cancelled", result)
	}
	if params := sink.wait(t, "chat/error"); params["code"] != "cancelled" {
		t.Fatalf("chat/error after cancel = %#v, want cancelled", params)
	}
	_, rpcErr = session.handle(context.Background(), chatTestCancelRequest(t, "chat-1"))
	if rpcErr == nil {
		t.Fatal("second cancel was accepted, want not_running")
	}
	if data, _ := rpcErr.Data.(map[string]string); data["code"] != "not_running" {
		t.Fatalf("second cancel = %#v, want not_running", rpcErr)
	}
}

func TestChatErrorCodeClassifiesFailures(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		ctxErr error
		code   string
	}{
		{"cancelled", context.Canceled, context.Canceled, "cancelled"},
		{"timeout", context.DeadlineExceeded, nil, "timeout"},
		{"duplicate request", errDuplicateRequest, nil, "duplicate_request"},
		{"foreign session", &orchestration.SessionError{Kind: orchestration.ErrSessionForeign, ID: "ses_x", Provider: "codex", Model: "gpt"}, nil, "session_conflict"},
		{"expired session", orchestration.ErrSessionExpired, nil, "session_expired"},
		{"closed session", orchestration.ErrSessionClosed, nil, "session_closed"},
		{"unavailable session", orchestration.ErrSessionUnavailable, nil, "session_unavailable"},
		{"generic", errors.New("boom"), nil, "chat_failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, message := chatErrorCode(tc.err, tc.ctxErr)
			if code != tc.code {
				t.Errorf("code = %q, want %q", code, tc.code)
			}
			if strings.Contains(message, "ses_") {
				t.Errorf("message %q leaks a session handle", message)
			}
		})
	}
}
