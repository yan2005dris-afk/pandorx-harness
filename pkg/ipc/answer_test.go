package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"
)

// fakeCheckpoint is the broker's checkpoint payload as it travels on the wire.
type fakeCheckpoint struct {
	Protocol    string           `json:"protocol"`
	Version     int              `json:"version"`
	Type        string           `json:"type"`
	RequestID   string           `json:"request_id"`
	JobID       string           `json:"job_id"`
	State       string           `json:"state"`
	Question    string           `json:"question"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multi_select"`
}

// fakeBrokerRequests reports the requests the fake broker received.
type fakeBrokerRequests struct {
	answers chan jobProtocolParams
	runs    chan jobProtocolParams
	reviews chan jobProtocolParams
}

// serveFakeBroker accepts the subscription and then answers checkpoint,
// answer, read and run authorization requests, reporting the mutations it
// received.
func serveFakeBroker(t *testing.T, conn net.Conn, jobID string, requests *fakeBrokerRequests) {
	t.Helper()
	defer func() { _ = conn.Close() }()
	scanner := bufio.NewScanner(conn)
	encoder := json.NewEncoder(conn)
	if !scanner.Scan() {
		return
	}
	var subscribeFrame jobRPCRequest
	if json.Unmarshal(scanner.Bytes(), &subscribeFrame) != nil {
		return
	}
	var subscribe jobProtocolParams
	if json.Unmarshal(subscribeFrame.Params, &subscribe) != nil {
		return
	}
	_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: subscribeFrame.ID, Result: jobSubscriptionAccepted{
		Protocol: Protocol, Version: 1, Type: "accepted", RequestID: subscribe.RequestID,
		SubscriptionID: "sub-fake", JobID: jobID, AfterCursor: 0,
	}})
	for scanner.Scan() {
		var frame jobRPCRequest
		if json.Unmarshal(scanner.Bytes(), &frame) != nil {
			return
		}
		var params jobProtocolParams
		if json.Unmarshal(frame.Params, &params) != nil {
			return
		}
		switch frame.Method {
		case "jobs/checkpoint":
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: fakeCheckpoint{
				Protocol: Protocol, Version: 1, Type: "checkpoint", RequestID: params.RequestID,
				JobID: jobID, State: "needs_input", Question: "¿Qué hago?",
				Options: []QuestionOption{{Label: "Sí", Recommended: true}, {Label: "No"}}, MultiSelect: true,
			}})
		case "tasks/list":
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: TaskList{
				Schema: TaskListSchema,
				Tasks:  []TaskSummary{{Schema: TaskSummarySchema, TaskFields: TaskFields{ID: "task-1", Slug: "flow", Title: "Flujo", Status: "progress", Revision: 3}}},
			}})
		case "runs/show":
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: Run{
				Schema: RunSchema, ID: "run_1", Task: RunTask{Slug: "flow", Representation: "sqlite", Revision: 3, Status: "progress", PlanHash: "sha256:plan"},
				State: "running", Generation: 2,
			}})
		case "runs/authorize":
			if params.TaskSlug == "missing" {
				_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Error: &jobRPCError{
					Code: -32004, Message: "task not found",
					Data: map[string]any{"protocol": Protocol, "version": 1, "type": "error", "request_id": params.RequestID,
						"error": map[string]string{"code": "task_not_found"}},
				}})
				continue
			}
			requests.runs <- params
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: Run{
				Schema: RunSchema, ID: "run_authorized", Task: RunTask{Slug: params.TaskSlug, Representation: "sqlite", Revision: 4, Status: "progress", PlanHash: "sha256:plan"},
				Authorization: RunAuthorization{Basis: "approval", ApprovalID: "apr_1"}, State: "dispatched", Generation: 1,
			}})
		case "conversation/show":
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: Conversation{
				Schema: ConversationSchema, ID: "cs_1", MessageCount: 1,
				Messages: []Message{{Schema: MessageSchema, ID: "cm_1", ConversationID: "cs_1", Role: "user", Content: "hola"}},
			}})
		case "tasks/show":
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: TaskDetail{
				Schema: TaskDetailSchema, TaskFields: TaskFields{ID: "task-1", Slug: "flow", Title: "Flujo", Status: "progress", Revision: 3},
				PlanMarkdown: "# Plan", Subtasks: []TaskSubtask{{ID: "st_1", Seq: 1, Title: "Uno", Role: "implementer", Status: "done"}},
			}})
		case "jobs/answer":
			requests.answers <- params
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: map[string]any{
				"protocol": Protocol, "version": 1, "type": "answer_accepted",
				"request_id": params.RequestID, "job_id": jobID, "already_answered": true,
			}})
		case "jobs/review":
			requests.reviews <- params
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: ReviewDecisionResult{
				Schema: ReviewDecisionResultSchema, CommandID: params.CommandID, Accepted: true,
				Transition: ReviewTransition{Confirmed: true, LineageID: "lin_1", LineageState: "approved", JobState: "done", ApprovalID: "apr_review"},
			}})
		}
	}
}

// startFakeSession connects a session to the fake broker and waits for it.
func startFakeSession(t *testing.T, jobID string) (*Session, *fakeBrokerRequests) {
	t.Helper()
	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	store, err := NewCursorStore(workspace, dbPath, jobID, Protocol+"/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	clientConn, serverConn := net.Pipe()
	session := NewSession(func(context.Context) (net.Conn, error) { return clientConn, nil }, store, jobID)
	connected := make(chan struct{}, 1)
	session.OnState = func(state State) {
		if state == StateConnected {
			connected <- struct{}{}
		}
	}
	requests := &fakeBrokerRequests{answers: make(chan jobProtocolParams, 4), runs: make(chan jobProtocolParams, 4), reviews: make(chan jobProtocolParams, 4)}
	go serveFakeBroker(t, serverConn, jobID, requests)
	if err := session.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Stop)
	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("the subscription never connected")
	}
	return session, requests
}

// TestSessionReadsCheckpointAndAnswers proves S5/S6: the checkpoint question
// comes from the broker, and both a text answer and a multi-select answer are
// sent over the same governed subscription.
func TestSessionReadsCheckpointAndAnswers(t *testing.T) {
	session, broker := startFakeSession(t, "answer-job")
	ctx := context.Background()

	checkpoint, err := session.Checkpoint(ctx)
	if err != nil {
		t.Fatalf("Checkpoint: %v", err)
	}
	if checkpoint.State != "needs_input" || checkpoint.Question != "¿Qué hago?" || !checkpoint.MultiSelect ||
		len(checkpoint.Options) != 2 || !checkpoint.Options[0].Recommended {
		t.Fatalf("checkpoint = %+v, want the broker's question", checkpoint)
	}

	accepted, err := session.Answer(ctx, "Sí, aplica el cambio")
	if err != nil || !accepted.AlreadyAnswered {
		t.Fatalf("Answer = (%+v, %v), want the repeated acceptance", accepted, err)
	}
	if got := <-broker.answers; got.Answer != "Sí, aplica el cambio" || got.Type != "answer" {
		t.Fatalf("broker received %+v", got)
	}

	if _, err := session.AnswerSelections(ctx, []string{"Sí", "No"}); err != nil {
		t.Fatalf("AnswerSelections: %v", err)
	}
	if got := <-broker.answers; len(got.Selections) != 2 || got.Selections[0] != "Sí" || got.Answer != "" {
		t.Fatalf("broker received %+v, want the selections without text", got)
	}
}

// TestAnswerWithoutLiveSubscriptionFails is S5: without an accepted
// subscription there is nothing to answer or read on.
func TestAnswerWithoutLiveSubscriptionFails(t *testing.T) {
	session := NewSession(func(context.Context) (net.Conn, error) { return nil, nil }, nil, "answer-job")
	if _, err := session.Answer(context.Background(), "respuesta"); !errors.Is(err, ErrNoLiveSession) {
		t.Fatalf("Answer without a subscription = %v, want ErrNoLiveSession", err)
	}
	if _, err := session.Checkpoint(context.Background()); !errors.Is(err, ErrNoLiveSession) {
		t.Fatalf("Checkpoint without a subscription = %v, want ErrNoLiveSession", err)
	}
}

// TestSessionReadsTasks proves the A46 task reads travel over IPC with their
// versioned schema and never expose an internal field.
func TestSessionReadsTasks(t *testing.T) {
	session, _ := startFakeSession(t, "tasks-job")
	ctx := context.Background()

	list, err := session.Tasks(ctx, "progress")
	if err != nil {
		t.Fatalf("Tasks: %v", err)
	}
	if list.Schema != TaskListSchema || len(list.Tasks) != 1 || list.Tasks[0].Slug != "flow" || list.Tasks[0].Revision != 3 {
		t.Fatalf("task list = %+v, want the versioned summary of flow", list)
	}
	detail, err := session.Task(ctx, "flow")
	if err != nil {
		t.Fatalf("Task: %v", err)
	}
	if detail.Schema != TaskDetailSchema || detail.PlanMarkdown != "# Plan" || len(detail.Subtasks) != 1 || detail.Subtasks[0].Status != "done" {
		t.Fatalf("task detail = %+v, want the plan and its subtask", detail)
	}

	run, err := session.ReadRun(ctx, "run_1")
	if err != nil {
		t.Fatalf("ReadRun: %v", err)
	}
	if run.Schema != RunSchema || run.State != "running" || run.Task.Slug != "flow" || run.Generation != 2 {
		t.Fatalf("run = %+v, want the projected run", run)
	}
	conversation, err := session.ReadConversation(ctx, "cs_1")
	if err != nil {
		t.Fatalf("ReadConversation: %v", err)
	}
	if conversation.Schema != ConversationSchema || conversation.ID != "cs_1" || len(conversation.Messages) != 1 || conversation.Messages[0].Content != "hola" {
		t.Fatalf("conversation = %+v, want its newest message", conversation)
	}
}

// TestSessionAuthorizesRun proves the run authorization travels over IPC with
// its A46 projection, and a broker refusal keeps its stable application code.
func TestSessionAuthorizesRun(t *testing.T) {
	session, broker := startFakeSession(t, "authorize-job")
	ctx := context.Background()

	run, err := session.AuthorizeRun(ctx, RunAuthorizationRequest{TaskSlug: "flow", Task: "do it", CommandID: "cmd-1"})
	if err != nil {
		t.Fatalf("AuthorizeRun: %v", err)
	}
	if run.Schema != RunSchema || run.ID != "run_authorized" || run.State != "dispatched" || run.Task.Slug != "flow" {
		t.Fatalf("run = %+v, want the authorized run", run)
	}
	if got := <-broker.runs; got.TaskSlug != "flow" || got.Task != "do it" || got.CommandID != "cmd-1" {
		t.Fatalf("broker received %+v", got)
	}

	_, err = session.AuthorizeRun(ctx, RunAuthorizationRequest{TaskSlug: "missing"})
	var failure *RPCFailure
	if !errors.As(err, &failure) || failure.AppCode() != "task_not_found" {
		t.Fatalf("refused AuthorizeRun = %v, want the task_not_found failure", err)
	}
}

// TestSessionReviewsJob proves the review decision travels over the live
// subscription and that the client keeps acceptance and transition apart.
func TestSessionReviewsJob(t *testing.T) {
	session, broker := startFakeSession(t, "review-job")
	ctx := context.Background()

	result, err := session.ReviewJob(ctx, ReviewDecisionRequest{
		Decision: "approve", Feedback: "looks good", CommandID: "cmd-review", ExpectedReviewRevision: 2,
	})
	if err != nil {
		t.Fatalf("ReviewJob: %v", err)
	}
	if result.Schema != ReviewDecisionResultSchema || !result.Accepted || !result.Transition.Confirmed ||
		result.Transition.LineageState != "approved" || result.Transition.ApprovalID != "apr_review" {
		t.Fatalf("review result = %+v, want the confirmed approval", result)
	}
	if got := <-broker.reviews; got.Decision != "approve" || got.Feedback != "looks good" || got.CommandID != "cmd-review" || got.ExpectedReviewRevision != 2 {
		t.Fatalf("broker received %+v", got)
	}
}
