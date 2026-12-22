package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"
)

// StudioClient is a JSON-RPC client for the Studio calls of the local broker.
// It dials the socket, sends one request at a time and never subscribes to a
// Job or opens the workspace database.
type StudioClient struct {
	conn    net.Conn
	scanner *bufio.Scanner
	mu      sync.Mutex
	nextID  uint64
}

// DialStudio opens the local broker socket for Studio reads.
func DialStudio(ctx context.Context, socketPath string) (*StudioClient, error) {
	if socketPath == "" {
		return nil, fmt.Errorf("ipc: studio socket path is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("ipc: dial studio broker: %w", err)
	}
	return newStudioClient(conn), nil
}

func newStudioClient(conn net.Conn) *StudioClient {
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), MaxFrame)
	return &StudioClient{conn: conn, scanner: scanner}
}

// Close ends the connection.
func (c *StudioClient) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// request sends one protocol request and waits for its response, skipping
// job event notifications.
func (c *StudioClient) request(ctx context.Context, method, kind string, params ProtocolParams) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextID++
	requestID := kind + "-" + strconv.FormatUint(c.nextID, 10)
	params.Protocol, params.Version, params.Type, params.RequestID = jobSubscriptionClientProtocol, 1, kind, requestID
	paramsBytes, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	id, err := json.Marshal(requestID)
	if err != nil {
		return nil, err
	}
	frame, err := json.Marshal(jobRPCRequest{JSONRPC: "2.0", ID: id, Method: method, Params: paramsBytes})
	if err != nil {
		return nil, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(30 * time.Second)
	}
	if err := c.conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	defer c.conn.SetDeadline(time.Time{})
	if err := writeJobSubscriptionFrame(c.conn, frame); err != nil {
		return nil, err
	}
	for {
		response, notification, _, err := readJobSubscriptionMessage(c.scanner)
		if err != nil {
			return nil, err
		}
		if notification.JSONRPC != "" {
			continue
		}
		var responseID string
		if err := json.Unmarshal(response.ID, &responseID); err != nil || responseID != requestID {
			continue
		}
		if response.Error != nil {
			return nil, &RPCFailure{Code: response.Error.Code, Message: response.Error.Message, Data: response.Error.Data}
		}
		return response.Result, nil
	}
}

// Tasks lists the tasks of the workspace, optionally filtered by status.
func (c *StudioClient) Tasks(ctx context.Context, status string) (TaskList, error) {
	raw, err := c.request(ctx, "tasks/list", "tasks_list", ProtocolParams{Status: status})
	if err != nil {
		return TaskList{}, err
	}
	var list TaskList
	if err := decodeResult(raw, &list); err != nil {
		return TaskList{}, err
	}
	if list.Schema != TaskListSchema {
		return TaskList{}, fmt.Errorf("ipc: unexpected task list schema %q", list.Schema)
	}
	return list, nil
}

// Task reads one task by slug with its plan and subtasks.
func (c *StudioClient) Task(ctx context.Context, slug string) (TaskDetail, error) {
	raw, err := c.request(ctx, "tasks/show", "tasks_show", ProtocolParams{TaskSlug: slug})
	if err != nil {
		return TaskDetail{}, err
	}
	var detail TaskDetail
	if err := decodeResult(raw, &detail); err != nil {
		return TaskDetail{}, err
	}
	if detail.Schema != TaskDetailSchema {
		return TaskDetail{}, fmt.Errorf("ipc: unexpected task schema %q", detail.Schema)
	}
	return detail, nil
}

// ReadRun reads one ExecutionRun by id.
func (c *StudioClient) ReadRun(ctx context.Context, id string) (Run, error) {
	raw, err := c.request(ctx, "runs/show", "runs_show", ProtocolParams{RunID: id})
	if err != nil {
		return Run{}, err
	}
	var run Run
	if err := decodeResult(raw, &run); err != nil {
		return Run{}, err
	}
	if run.Schema != RunSchema {
		return Run{}, fmt.Errorf("ipc: unexpected run schema %q", run.Schema)
	}
	return run, nil
}

// ReadConversation reads one conversation with its newest messages.
func (c *StudioClient) ReadConversation(ctx context.Context, id string) (Conversation, error) {
	raw, err := c.request(ctx, "conversation/show", "conversation_show", ProtocolParams{ConversationID: id})
	if err != nil {
		return Conversation{}, err
	}
	var conversation Conversation
	if err := decodeResult(raw, &conversation); err != nil {
		return Conversation{}, err
	}
	if conversation.Schema != ConversationSchema {
		return Conversation{}, fmt.Errorf("ipc: unexpected conversation schema %q", conversation.Schema)
	}
	return conversation, nil
}

// ChatSend sends one message to a conversation and waits for the whole answer.
// The caller's context bounds it; without a deadline, one is set for the turn.
func (c *StudioClient) ChatSend(ctx context.Context, request ChatSendRequest) (ChatSendResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	raw, err := c.request(ctx, "chat/send", "chat_send", ProtocolParams{
		ConversationID: request.ConversationID, TaskID: request.TaskID, LineageID: request.LineageID,
		Agent: request.Agent, Message: request.Message,
	})
	if err != nil {
		return ChatSendResult{}, err
	}
	var result ChatSendResult
	err = decodeResult(raw, &result)
	return result, err
}
