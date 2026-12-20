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

// serveFakeBroker accepts the subscription and then answers checkpoint and
// answer requests, reporting every answer params it received.
func serveFakeBroker(t *testing.T, conn net.Conn, jobID string, answers chan<- jobProtocolParams) {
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
		case "jobs/answer":
			answers <- params
			_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: frame.ID, Result: map[string]any{
				"protocol": Protocol, "version": 1, "type": "answer_accepted",
				"request_id": params.RequestID, "job_id": jobID, "already_answered": true,
			}})
		}
	}
}

// startFakeSession connects a session to the fake broker and waits for it.
func startFakeSession(t *testing.T, jobID string) (*Session, chan jobProtocolParams) {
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
	answers := make(chan jobProtocolParams, 4)
	go serveFakeBroker(t, serverConn, jobID, answers)
	if err := session.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Stop)
	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("the subscription never connected")
	}
	return session, answers
}

// TestSessionReadsCheckpointAndAnswers proves S5/S6: the checkpoint question
// comes from the broker, and both a text answer and a multi-select answer are
// sent over the same governed subscription.
func TestSessionReadsCheckpointAndAnswers(t *testing.T) {
	session, answers := startFakeSession(t, "answer-job")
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
	if got := <-answers; got.Answer != "Sí, aplica el cambio" || got.Type != "answer" {
		t.Fatalf("broker received %+v", got)
	}

	if _, err := session.AnswerSelections(ctx, []string{"Sí", "No"}); err != nil {
		t.Fatalf("AnswerSelections: %v", err)
	}
	if got := <-answers; len(got.Selections) != 2 || got.Selections[0] != "Sí" || got.Answer != "" {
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
