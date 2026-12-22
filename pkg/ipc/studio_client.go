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
	// dial reopens the broker connection after the broker closed an idle one.
	dial func(context.Context) (net.Conn, error)
	mu   sync.Mutex
	// nextID names requests.
	nextID uint64
	// writeMu serializes frames: a cancellation is written while a turn holds
	// mu waiting for its answer.
	writeMu sync.Mutex
}

// DialStudio opens the local broker socket for Studio reads.
func DialStudio(ctx context.Context, socketPath string) (*StudioClient, error) {
	if socketPath == "" {
		return nil, fmt.Errorf("ipc: studio socket path is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	client := &StudioClient{dial: func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socketPath)
	}}
	if err := client.connect(ctx); err != nil {
		return nil, err
	}
	return client, nil
}

func newStudioClient(conn net.Conn) *StudioClient {
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 64*1024), MaxFrame)
	return &StudioClient{conn: conn, scanner: scanner}
}

// connect opens the broker connection and resets the frame scanner.
func (c *StudioClient) connect(ctx context.Context) error {
	conn, err := c.dial(ctx)
	if err != nil {
		return fmt.Errorf("ipc: dial studio broker: %w", err)
	}
	c.conn = conn
	c.scanner = bufio.NewScanner(conn)
	c.scanner.Buffer(make([]byte, 0, 64*1024), MaxFrame)
	return nil
}

// reconnect replaces a connection the broker closed, for example after its
// idle read timeout. A frame that failed to write is safe to resend: the
// broker never received it complete.
func (c *StudioClient) reconnect(ctx context.Context) error {
	if c.dial == nil {
		return fmt.Errorf("ipc: studio client cannot reconnect")
	}
	if c.conn != nil {
		_ = c.conn.Close()
	}
	return c.connect(ctx)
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
	send := func() error {
		if err := c.conn.SetDeadline(deadline); err != nil {
			return err
		}
		return writeJobSubscriptionFrame(c.conn, frame)
	}
	defer func() { _ = c.conn.SetDeadline(time.Time{}) }()
	if err := send(); err != nil {
		if reconnectErr := c.reconnect(ctx); reconnectErr != nil {
			return nil, err
		}
		if err := send(); err != nil {
			return nil, err
		}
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

// CreateTask creates a task on the board, or updates it when the request
// carries its expected revision, and returns its A46 detail.
func (c *StudioClient) CreateTask(ctx context.Context, request TaskMutationRequest) (TaskDetail, error) {
	return c.mutateTask(ctx, "tasks/create", "tasks_create", request)
}

// MoveTask moves one task to another board column and returns its A46 detail.
func (c *StudioClient) MoveTask(ctx context.Context, request TaskMutationRequest) (TaskDetail, error) {
	return c.mutateTask(ctx, "tasks/move", "tasks_move", request)
}

// mutateTask sends one board write and validates the returned projection.
func (c *StudioClient) mutateTask(ctx context.Context, method, kind string, request TaskMutationRequest) (TaskDetail, error) {
	raw, err := c.request(ctx, method, kind, ProtocolParams{
		TaskSlug: request.Slug, Title: request.Title, Status: request.Status, ExpectedRevision: request.ExpectedRevision,
	})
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

// Conversations lists the stored conversations of the workspace, newest first.
func (c *StudioClient) Conversations(ctx context.Context) (ConversationList, error) {
	raw, err := c.request(ctx, "conversations/list", "conversations_list", ProtocolParams{})
	if err != nil {
		return ConversationList{}, err
	}
	var list ConversationList
	if err := decodeResult(raw, &list); err != nil {
		return ConversationList{}, err
	}
	if list.Schema != ConversationListSchema {
		return ConversationList{}, fmt.Errorf("ipc: unexpected conversation list schema %q", list.Schema)
	}
	return list, nil
}

// writeFrame writes one request frame. Frames are serialized because a chat
// cancellation is written while a turn holds the client.
func (c *StudioClient) writeFrame(frameID, method string, params ProtocolParams) error {
	paramsBytes, err := json.Marshal(params)
	if err != nil {
		return err
	}
	frame, err := json.Marshal(jobRPCRequest{JSONRPC: "2.0", ID: json.RawMessage(strconv.Quote(frameID)), Method: method, Params: paramsBytes})
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return writeJobSubscriptionFrame(c.conn, frame)
}

// writeFrameReconnecting resends a frame once after replacing an idle
// connection the broker closed.
func (c *StudioClient) writeFrameReconnecting(ctx context.Context, frameID, method string, params ProtocolParams) error {
	if err := c.writeFrame(frameID, method, params); err != nil {
		if reconnectErr := c.reconnect(ctx); reconnectErr != nil {
			return err
		}
		return c.writeFrame(frameID, method, params)
	}
	return nil
}

// armDeadline bounds the exchange with the context deadline, or with a default
// when it has none.
func (c *StudioClient) armDeadline(ctx context.Context) error {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(30 * time.Second)
	}
	return c.conn.SetDeadline(deadline)
}

// readResponse reads frames until the response of frameID arrives, returning
// the notifications seen before it in order.
func (c *StudioClient) readResponse(frameID string) (jobRPCResponse, []jobRPCNotification, error) {
	var notifications []jobRPCNotification
	for {
		response, notification, isNotification, err := readJobSubscriptionMessage(c.scanner)
		if err != nil {
			return jobRPCResponse{}, nil, err
		}
		if isNotification {
			notifications = append(notifications, notification)
			continue
		}
		var responseID string
		if err := json.Unmarshal(response.ID, &responseID); err != nil || responseID != frameID {
			continue
		}
		return response, notifications, nil
	}
}

// ChatSend sends one message to a conversation and streams its answer through
// onDelta. It returns the answer when chat/done arrives, or a *ChatFailure when
// the turn reports chat/error. The caller's context bounds the whole turn.
func (c *StudioClient) ChatSend(ctx context.Context, request ChatSendRequest, onDelta func(string)) (ChatSendResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() { _ = c.conn.SetDeadline(time.Time{}) }()
	if err := c.armDeadline(ctx); err != nil {
		if reconnectErr := c.reconnect(ctx); reconnectErr != nil {
			return ChatSendResult{}, err
		}
		if err := c.armDeadline(ctx); err != nil {
			return ChatSendResult{}, err
		}
	}
	c.nextID++
	// The request id is persisted with the messages for idempotency, so it
	// must be unique across processes: the per-process counter alone would
	// repeat after a restart and look like a resent frame.
	requestID := "chat_send-" + strconv.FormatInt(time.Now().UnixNano(), 10) + "-" + strconv.FormatUint(c.nextID, 10)
	if err := c.writeFrameReconnecting(ctx, requestID, "chat/send", ProtocolParams{
		Protocol: jobSubscriptionClientProtocol, Version: 1, Type: "chat_send", RequestID: requestID,
		ConversationID: request.ConversationID, TaskID: request.TaskID, LineageID: request.LineageID,
		Agent: request.Agent, Message: request.Message,
	}); err != nil {
		return ChatSendResult{}, err
	}
	response, pending, err := c.readResponse(requestID)
	if err != nil {
		return ChatSendResult{}, err
	}
	if response.Error != nil {
		return ChatSendResult{}, &RPCFailure{Code: response.Error.Code, Message: response.Error.Message, Data: response.Error.Data}
	}
	// The broker may stream before the acceptance is read: the early
	// notifications are consumed in order after it.
	for _, notification := range pending {
		if result, done, err := consumeChatNotification(notification, requestID, onDelta); err != nil || done {
			return result, err
		}
	}
	for {
		_, notification, isNotification, err := readJobSubscriptionMessage(c.scanner)
		if err != nil {
			return ChatSendResult{}, err
		}
		if !isNotification {
			continue
		}
		if result, done, err := consumeChatNotification(notification, requestID, onDelta); err != nil || done {
			return result, err
		}
	}
}

// ChatCancel asks the broker to stop the chat turn with requestID, or whichever
// turn runs when it is empty. It only writes the request: the streaming
// ChatSend owns the reads and reports the outcome as chat/error.
func (c *StudioClient) ChatCancel(ctx context.Context, requestID string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	frameID := requestID
	if frameID == "" {
		frameID = "chat_cancel-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return c.writeFrame(frameID, "chat/cancel", ProtocolParams{
		Protocol: jobSubscriptionClientProtocol, Version: 1, Type: "chat_cancel", RequestID: requestID,
	})
}

// consumeChatNotification delivers one chat notification of requestID. It
// reports done when the turn ended, with its result or its typed error, and
// ignores notifications of other requests and other events.
func consumeChatNotification(notification jobRPCNotification, requestID string, onDelta func(string)) (ChatSendResult, bool, error) {
	payload, err := json.Marshal(notification.Params)
	if err != nil {
		return ChatSendResult{}, false, err
	}
	switch notification.Method {
	case "chat/delta":
		var delta ChatDelta
		if err := json.Unmarshal(payload, &delta); err != nil || delta.RequestID != requestID {
			return ChatSendResult{}, false, err
		}
		if onDelta != nil {
			onDelta(delta.Delta)
		}
	case "chat/done":
		var done ChatDone
		if err := json.Unmarshal(payload, &done); err != nil || done.RequestID != requestID {
			return ChatSendResult{}, false, err
		}
		return done.ChatSendResult, true, nil
	case "chat/error":
		var failure ChatError
		if err := json.Unmarshal(payload, &failure); err != nil || failure.RequestID != requestID {
			return ChatSendResult{}, false, err
		}
		return ChatSendResult{}, true, &ChatFailure{RequestID: failure.RequestID, Code: failure.Code, Message: failure.Message}
	}
	return ChatSendResult{}, false, nil
}
