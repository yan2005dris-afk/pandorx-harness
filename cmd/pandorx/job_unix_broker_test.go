//go:build linux || darwin

package main

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestJobUnixBrokerStreamsEventsAndEOFDoesNotMutateJob(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workspace + "/.pandorx/pandorx.db"
	seedNeedsInputJob(t, dbPath, "unix-broker-subscription", "Synthetic current question")

	socketPath := startJobUnixBrokerForTest(t, workspace, dbPath, defaultJobUnixBrokerLimits)
	conn := dialJobUnixBrokerForTest(t, socketPath)
	reader := json.NewDecoder(conn)
	accepted := subscribeJobUnixBroker(t, conn, reader, "subscribe-1", "unix-broker-subscription", 0)
	acceptedResult := accepted["result"].(map[string]any)
	if acceptedResult["type"] != "accepted" || acceptedResult["after_cursor"] != float64(0) {
		t.Fatalf("subscribe response = %#v", accepted)
	}
	first, second, checkpoint := readJobUnixBrokerEvent(t, conn, reader), readJobUnixBrokerEvent(t, conn, reader), readJobUnixBrokerEvent(t, conn, reader)
	firstCursor, secondCursor := first["cursor"].(float64), second["cursor"].(float64)
	if !(firstCursor < secondCursor && secondCursor < checkpoint["cursor"].(float64)) {
		t.Fatalf("event cursors are not ordered: %v, %v, %v", firstCursor, secondCursor, checkpoint["cursor"])
	}
	if checkpoint["state"] != "needs_input" {
		t.Fatalf("latest event state = %v, want needs_input", checkpoint["state"])
	}
	_ = conn.Close()
	if stored := getJob(t, dbPath, "unix-broker-subscription"); stored.State != "needs_input" {
		t.Fatalf("job after EOF = %q, want needs_input", stored.State)
	}
	resumed := dialJobUnixBrokerForTest(t, socketPath)
	defer resumed.Close()
	resumedReader := json.NewDecoder(resumed)
	response := subscribeJobUnixBroker(t, resumed, resumedReader, "subscribe-2", "unix-broker-subscription", firstCursor)
	result := response["result"].(map[string]any)
	if result["after_cursor"] != firstCursor {
		t.Fatalf("resume response = %#v", response)
	}
	resumedEvent := readJobUnixBrokerEvent(t, resumed, resumedReader)
	if resumedEvent["cursor"] != secondCursor {
		t.Fatalf("exclusive resume cursor = %v, want %v", resumedEvent["cursor"], secondCursor)
	}
}
func startJobUnixBrokerForTest(t *testing.T, workspace, dbPath string, limits jobUnixBrokerLimits) string {
	t.Helper()
	socketPath := tempJobUnixSocketPath(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serveJobUnixBrokerWithLimits(ctx, socketPath, workspace, dbPath, limits) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("unix broker exited: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("unix broker did not stop after cancellation")
		}
	})
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: socketPath, Net: "unix"})
		if err == nil {
			_ = conn.Close()
			return socketPath
		}
	}
	t.Fatal("unix broker did not create its socket")
	return ""
}

func dialJobUnixBrokerForTest(t *testing.T, socketPath string) *net.UnixConn {
	t.Helper()
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: socketPath, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func writeJobUnixBrokerRequest(t *testing.T, conn *net.UnixConn, id, method string, params any) {
	t.Helper()
	data := append(mustJSON(t, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}), '\n')
	if _, err := conn.Write(data); err != nil {
		t.Fatalf("write request: %v", err)
	}
}

func subscribeJobUnixBroker(t *testing.T, conn *net.UnixConn, reader *json.Decoder, id, jobID string, afterCursor any) map[string]any {
	t.Helper()
	writeJobUnixBrokerRequest(t, conn, id, "jobs/subscribe", map[string]any{
		"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe", "request_id": id, "job_id": jobID, "after_cursor": afterCursor,
	})
	return readJobUnixBrokerMessage(t, conn, reader)
}

func readJobUnixBrokerEvent(t *testing.T, conn *net.UnixConn, reader *json.Decoder) map[string]any {
	return readJobUnixBrokerMessage(t, conn, reader)["params"].(map[string]any)["event"].(map[string]any)
}

func readJobUnixBrokerMessage(t *testing.T, conn *net.UnixConn, reader *json.Decoder) map[string]any {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var message map[string]any
	if err := reader.Decode(&message); err != nil {
		t.Fatalf("decode broker response: %v", err)
	}
	return message
}
