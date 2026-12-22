package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
)

// respondOnce reads one request frame from conn and writes the messages the
// handler returns, in order.
func respondOnce(t *testing.T, conn net.Conn, handle func(RPCRequest) []any) {
	t.Helper()
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		t.Error("no request frame received")
		return
	}
	var request RPCRequest
	if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
		t.Errorf("decode request: %v", err)
		return
	}
	for _, message := range handle(request) {
		frame, err := json.Marshal(message)
		if err != nil {
			t.Errorf("encode response: %v", err)
			return
		}
		if err := writeJobSubscriptionFrame(conn, frame); err != nil {
			t.Errorf("write response: %v", err)
			return
		}
	}
}

func TestStudioClientTasksSkipsNotifications(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	go respondOnce(t, serverConn, func(request RPCRequest) []any {
		var idText string
		if err := json.Unmarshal(request.ID, &idText); err != nil {
			t.Errorf("decode request id: %v", err)
		}
		var params ProtocolParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			t.Errorf("decode params: %v", err)
		}
		if params.Type != "tasks_list" || params.RequestID != idText {
			t.Errorf("params = %+v, want a tasks_list request matching the id", params)
		}
		notification := RPCNotification{JSONRPC: "2.0", Method: "jobs/event", Params: map[string]any{"type": "job_event"}}
		response := RPCResponse{JSONRPC: "2.0", ID: request.ID, Result: map[string]any{"schema": TaskListSchema, "tasks": []any{}}}
		return []any{notification, response}
	})

	client := newStudioClient(clientConn)
	list, err := client.Tasks(context.Background(), "")
	if err != nil {
		t.Fatalf("Tasks: %v", err)
	}
	if list.Schema != TaskListSchema {
		t.Errorf("schema = %q, want %q", list.Schema, TaskListSchema)
	}
}

func TestStudioClientSurfacesRPCFailure(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	go respondOnce(t, serverConn, func(request RPCRequest) []any {
		return []any{RPCResponse{JSONRPC: "2.0", ID: request.ID, Error: &RPCError{Code: -32004, Message: "task not found"}}}
	})

	client := newStudioClient(clientConn)
	_, err := client.Task(context.Background(), "missing")
	var failure *RPCFailure
	if !errors.As(err, &failure) {
		t.Fatalf("err = %v, want an *RPCFailure", err)
	}
	if failure.Code != -32004 {
		t.Errorf("code = %d, want -32004", failure.Code)
	}
}

func TestStudioClientRejectsUnexpectedSchema(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	go respondOnce(t, serverConn, func(request RPCRequest) []any {
		return []any{RPCResponse{JSONRPC: "2.0", ID: request.ID, Result: map[string]any{"schema": "pandorx.studio.task_list/v0", "tasks": []any{}}}}
	})

	client := newStudioClient(clientConn)
	if _, err := client.Tasks(context.Background(), ""); err == nil {
		t.Fatal("Tasks accepted an unexpected schema")
	}
}

func TestStudioClientReportsClosedConnection(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	_ = serverConn.Close()

	client := newStudioClient(clientConn)
	if _, err := client.Tasks(context.Background(), ""); err == nil {
		t.Fatal("Tasks succeeded on a closed connection")
	}
}

func TestStudioClientTaskMutations(t *testing.T) {
	cases := []struct {
		name   string
		method string
		kind   string
		call   func(context.Context, *StudioClient) (TaskDetail, error)
		params ProtocolParams
	}{
		{
			name: "create", method: "tasks/create", kind: "tasks_create",
			call: func(ctx context.Context, c *StudioClient) (TaskDetail, error) {
				return c.CreateTask(ctx, TaskMutationRequest{Slug: "flow", Title: "Flujo", Status: "plan"})
			},
			params: ProtocolParams{TaskSlug: "flow", Title: "Flujo", Status: "plan"},
		},
		{
			name: "move", method: "tasks/move", kind: "tasks_move",
			call: func(ctx context.Context, c *StudioClient) (TaskDetail, error) {
				return c.MoveTask(ctx, TaskMutationRequest{Slug: "flow", Status: "review", ExpectedRevision: 3})
			},
			params: ProtocolParams{TaskSlug: "flow", Status: "review", ExpectedRevision: 3},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			defer clientConn.Close()
			defer serverConn.Close()

			go respondOnce(t, serverConn, func(request RPCRequest) []any {
				var params ProtocolParams
				if err := json.Unmarshal(request.Params, &params); err != nil {
					t.Errorf("decode params: %v", err)
				}
				if request.Method != tc.method || params.Type != tc.kind || params.TaskSlug != tc.params.TaskSlug ||
					params.Title != tc.params.Title || params.Status != tc.params.Status || params.ExpectedRevision != tc.params.ExpectedRevision {
					t.Errorf("request = %s %+v, want %s %+v", request.Method, params, tc.method, tc.params)
				}
				return []any{RPCResponse{JSONRPC: "2.0", ID: request.ID, Result: TaskDetail{
					Schema: TaskDetailSchema, TaskFields: TaskFields{Slug: "flow", Status: "review", Revision: 4},
				}}}
			})

			detail, err := tc.call(context.Background(), newStudioClient(clientConn))
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if detail.Schema != TaskDetailSchema || detail.Slug != "flow" || detail.Revision != 4 {
				t.Errorf("detail = %+v, want the task projection", detail)
			}
		})
	}
}

func TestStudioClientTaskMutationRejectsUnexpectedSchema(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	go respondOnce(t, serverConn, func(request RPCRequest) []any {
		return []any{RPCResponse{JSONRPC: "2.0", ID: request.ID, Result: TaskList{Schema: TaskListSchema}}}
	})

	client := newStudioClient(clientConn)
	if _, err := client.CreateTask(context.Background(), TaskMutationRequest{Slug: "flow", Title: "Flujo"}); err == nil {
		t.Fatal("CreateTask accepted an unexpected schema")
	}
}

func TestStudioClientChatSendStreamsDeltasAndReturnsTheAnswer(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	go respondOnce(t, serverConn, func(request RPCRequest) []any {
		var params ProtocolParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			t.Errorf("decode params: %v", err)
		}
		if params.Type != "chat_send" || params.Message != "hola" {
			t.Errorf("params = %+v, want a chat_send with the message", params)
		}
		notification := func(method string, payload any) RPCNotification {
			return RPCNotification{JSONRPC: "2.0", Method: method, Params: payload}
		}
		delta := func(requestID, text string) RPCNotification {
			return notification("chat/delta", ChatDelta{RequestID: requestID, ConversationID: "conv-1", Delta: text})
		}
		return []any{
			// A delta and a job event may arrive before the acceptance.
			delta(params.RequestID, "ho"),
			notification("jobs/event", map[string]any{"type": "job_event"}),
			RPCResponse{JSONRPC: "2.0", ID: request.ID, Result: ChatAccepted{RequestID: params.RequestID, ConversationID: "conv-1"}},
			// Another request is ignored, whatever it says.
			delta("other", "ajena"),
			notification("chat/done", ChatDone{RequestID: "other", ChatSendResult: ChatSendResult{Message: "ajena"}}),
			delta(params.RequestID, "la"),
			notification("chat/done", ChatDone{RequestID: params.RequestID, ChatSendResult: ChatSendResult{
				ConversationID: "conv-1", Message: "hola", Provider: "claude", SessionID: "sess-1",
			}}),
		}
	})

	var deltas []string
	result, err := newStudioClient(clientConn).ChatSend(context.Background(), ChatSendRequest{Message: "hola"}, func(delta string) {
		deltas = append(deltas, delta)
	})
	if err != nil {
		t.Fatalf("ChatSend: %v", err)
	}
	if strings.Join(deltas, "") != "hola" {
		t.Errorf("deltas = %q, want only the streamed answer of this request", deltas)
	}
	if result.Message != "hola" || result.Provider != "claude" || result.SessionID != "sess-1" {
		t.Errorf("result = %+v, want the done payload", result)
	}
}

func TestStudioClientChatSendReturnsTheTypedFailure(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	go respondOnce(t, serverConn, func(request RPCRequest) []any {
		var params ProtocolParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			t.Errorf("decode params: %v", err)
		}
		return []any{
			RPCResponse{JSONRPC: "2.0", ID: request.ID, Result: ChatAccepted{RequestID: params.RequestID, ConversationID: "conv-1"}},
			RPCNotification{JSONRPC: "2.0", Method: "chat/error", Params: ChatError{
				RequestID: params.RequestID, ConversationID: "conv-1", Code: "cancelled", Message: "cancelled",
			}},
		}
	})

	_, err := newStudioClient(clientConn).ChatSend(context.Background(), ChatSendRequest{Message: "hola"}, nil)
	var failure *ChatFailure
	if !errors.As(err, &failure) || failure.Code != "cancelled" {
		t.Fatalf("err = %v, want a cancelled *ChatFailure", err)
	}
}

func TestStudioClientReconnectsAfterAClosedIdleConnection(t *testing.T) {
	idleClient, idleServer := net.Pipe()
	_ = idleServer.Close() // the broker ended the idle connection
	nextClient, nextServer := net.Pipe()
	defer nextClient.Close()
	defer nextServer.Close()
	go respondOnce(t, nextServer, func(request RPCRequest) []any {
		return []any{RPCResponse{JSONRPC: "2.0", ID: request.ID, Result: map[string]any{"schema": TaskListSchema, "tasks": []any{}}}}
	})

	client := newStudioClient(idleClient)
	defer client.Close()
	dials := 0
	client.dial = func(context.Context) (net.Conn, error) {
		dials++
		return nextClient, nil
	}

	list, err := client.Tasks(context.Background(), "")
	if err != nil {
		t.Fatalf("Tasks: %v (dials=%d)", err, dials)
	}
	if dials != 1 {
		t.Errorf("dials = %d, want one reconnect", dials)
	}
	if list.Schema != TaskListSchema {
		t.Errorf("schema = %q, want %q", list.Schema, TaskListSchema)
	}
}
