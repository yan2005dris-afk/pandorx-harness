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

// TestSessionAnswersOverTheLiveSubscription is S5/S6: the answer goes over the
// accepted subscription (never SQLite) and the broker's acceptance, including
// a repeated answer, comes back typed.
func TestSessionAnswersOverTheLiveSubscription(t *testing.T) {
	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	store, err := NewCursorStore(workspace, dbPath, "answer-job", Protocol+"/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	clientConn, serverConn := net.Pipe()
	session := NewSession(func(context.Context) (net.Conn, error) { return clientConn, nil }, store, "answer-job")
	connected := make(chan struct{}, 1)
	session.OnState = func(state State) {
		if state == StateConnected {
			connected <- struct{}{}
		}
	}
	answers := make(chan jobProtocolParams, 1)

	go func() {
		defer func() { _ = serverConn.Close() }()
		scanner := bufio.NewScanner(serverConn)
		encoder := json.NewEncoder(serverConn)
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
			SubscriptionID: "sub-answer", JobID: "answer-job", AfterCursor: 0,
		}})
		if !scanner.Scan() {
			return
		}
		var answerFrame jobRPCRequest
		if json.Unmarshal(scanner.Bytes(), &answerFrame) != nil {
			return
		}
		var answer jobProtocolParams
		if json.Unmarshal(answerFrame.Params, &answer) != nil {
			return
		}
		answers <- answer
		_ = encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: answerFrame.ID, Result: map[string]any{
			"protocol": Protocol, "version": 1, "type": "answer_accepted",
			"request_id": answer.RequestID, "job_id": "answer-job", "already_answered": true,
		}})
		for scanner.Scan() {
		}
	}()

	if err := session.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer session.Stop()
	select {
	case <-connected:
	case <-time.After(3 * time.Second):
		t.Fatal("the subscription never connected")
	}
	accepted, err := session.Answer(context.Background(), "Sí, aplica el cambio")
	if err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if !accepted.AlreadyAnswered || accepted.JobID != "answer-job" {
		t.Fatalf("accepted = %+v, want the repeated answer of the job", accepted)
	}
	select {
	case answer := <-answers:
		if answer.Answer != "Sí, aplica el cambio" || answer.Type != "answer" || answer.JobID != "answer-job" {
			t.Fatalf("broker received %+v", answer)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the answer never reached the broker")
	}
}

// TestAnswerWithoutLiveSubscriptionFails is S5: without an accepted
// subscription there is nothing to answer on.
func TestAnswerWithoutLiveSubscriptionFails(t *testing.T) {
	session := NewSession(func(context.Context) (net.Conn, error) { return nil, nil }, nil, "answer-job")
	if _, err := session.Answer(context.Background(), "respuesta"); !errors.Is(err, ErrNoLiveSession) {
		t.Fatalf("Answer without a subscription = %v, want ErrNoLiveSession", err)
	}
}
