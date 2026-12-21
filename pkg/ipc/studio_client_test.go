package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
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
