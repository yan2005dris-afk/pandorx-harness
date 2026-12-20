package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// serveSubscription plays the broker: it reads one subscription request and
// accepts it at cursor. It sends one event, or holds the connection until the
// client stops when sendEvent is false.
func serveSubscription(t *testing.T, conn net.Conn, jobID string, cursor int64, sendEvent bool) {
	t.Helper()
	defer func() { _ = conn.Close() }()
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		t.Errorf("%s: no subscription request", jobID)
		return
	}
	var request jobRPCRequest
	if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
		t.Errorf("%s: decode request: %v", jobID, err)
		return
	}
	var params jobProtocolParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		t.Errorf("%s: decode params: %v", jobID, err)
		return
	}
	encoder := json.NewEncoder(conn)
	accepted := jobSubscriptionAccepted{
		Protocol: Protocol, Version: 1, Type: "accepted", RequestID: params.RequestID,
		SubscriptionID: "sub-" + jobID, JobID: jobID, AfterCursor: cursor,
	}
	if err := encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: request.ID, Result: accepted}); err != nil {
		t.Errorf("%s: write acceptance: %v", jobID, err)
		return
	}
	if !sendEvent {
		// Hold the accepted connection until the client closes it, so the
		// session stays connected while the test reads the state.
		scanner.Scan()
		return
	}
	envelope := EventEnvelope{
		Protocol: Protocol, Version: 1, Type: "job_event", SubscriptionID: accepted.SubscriptionID,
		Event: project.DelegateJobEvent{JobID: jobID, Cursor: cursor + 1},
	}
	if err := encoder.Encode(jobRPCNotification{JSONRPC: "2.0", Method: "jobs/event", Params: envelope}); err != nil {
		t.Errorf("%s: write event: %v", jobID, err)
	}
}

// TestSessionMarksStaleBetweenReconnections is S3: after the broker closes, the
// data is stale until the client reconnects and the stream is live again.
func TestSessionMarksStaleBetweenReconnections(t *testing.T) {
	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	store, err := NewCursorStore(workspace, dbPath, "session-job", Protocol+"/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	firstClient, firstServer := net.Pipe()
	secondClient, secondServer := net.Pipe()
	conns := make(chan net.Conn, 2)
	conns <- firstClient
	conns <- secondClient

	states := make(chan State, 16)
	session := NewSession(func(context.Context) (net.Conn, error) { return <-conns, nil }, store, "session-job")
	session.OnState = func(state State) { states <- state }

	go serveSubscription(t, firstServer, "session-job", 0, true)
	if err := session.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer session.Stop()

	expect := func(want State) {
		t.Helper()
		select {
		case got := <-states:
			if got != want {
				t.Fatalf("state = %q, want %q", got, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no %q state", want)
		}
	}
	expect(StateStale)     // Start: nothing is live yet
	expect(StateConnected) // the broker accepted

	go serveSubscription(t, secondServer, "session-job", 1, false)
	expect(StateStale)     // the stream ended and retries
	expect(StateConnected) // resumed from the confirmed cursor
}

// TestSessionKeepsABoundedEventWindow is S8: a long-lived UI keeps only the
// newest events and the confirmed cursor.
func TestSessionKeepsABoundedEventWindow(t *testing.T) {
	session := NewSession(func(context.Context) (net.Conn, error) { return nil, nil }, nil, "bounded-job")
	session.max = 3
	for cursor := int64(1); cursor <= 5; cursor++ {
		if err := session.consume(context.Background(), project.DelegateJobEvent{JobID: "bounded-job", Cursor: cursor}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := session.Snapshot()
	if snapshot.Cursor != 5 || len(snapshot.Events) != 3 || snapshot.Events[0].Cursor != 3 || snapshot.Events[2].Cursor != 5 {
		t.Fatalf("snapshot = %+v, want the last three events and cursor 5", snapshot)
	}
}

// TestSessionStopEndsTheStream is S8: Stop cancels a blocked stream and the
// session returns to idle; a second Start while running is a no-op.
func TestSessionStopEndsTheStream(t *testing.T) {
	session := NewSession(func(ctx context.Context) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil, "stop-job")
	if err := session.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := session.Start(context.Background()); err != nil {
		t.Fatalf("second Start = %v, want a no-op", err)
	}
	session.Stop()
	if got := session.Snapshot().State; got != StateIdle {
		t.Fatalf("state after Stop = %q, want idle", got)
	}
}
