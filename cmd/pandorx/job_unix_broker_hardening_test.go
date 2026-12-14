//go:build linux || darwin

package main

import (
	"encoding/json"
	"errors"
	"io"
	"testing"
	"time"
)

func TestJobUnixBrokerRejectsOversizedFrame(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workspace + "/.pandorx/pandorx.db"
	socketPath := startJobUnixBrokerForTest(t, workspace, dbPath, defaultJobUnixBrokerLimits)
	conn := dialJobUnixBrokerForTest(t, socketPath)
	defer conn.Close()

	frame := append(make([]byte, jobStdioMaxFrame+2), '\n')
	for len(frame) > 0 {
		written, err := conn.Write(frame)
		if err != nil {
			t.Fatal(err)
		}
		if written == 0 {
			t.Fatal("write oversized frame made no progress")
		}
		frame = frame[written:]
	}
	message := readJobUnixBrokerMessage(t, conn, json.NewDecoder(conn))
	if failure, ok := message["error"].(map[string]any); !ok || failure["code"] != float64(-32700) {
		t.Fatalf("oversized frame response = %#v", message)
	}
}

func TestJobUnixBrokerBoundsConnectionsAndIsolatesSlowClient(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workspace + "/.pandorx/pandorx.db"
	seedNeedsInputJob(t, dbPath, "slow-client-fixture", "Synthetic test question")
	limits := jobUnixBrokerLimits{maxConnections: 2, readTimeout: 2 * time.Second, writeTimeout: time.Second}
	socketPath := startJobUnixBrokerForTest(t, workspace, dbPath, limits)

	slow := dialJobUnixBrokerForTest(t, socketPath)
	defer slow.Close()
	if _, err := io.WriteString(slow, `{"jsonrpc":"2.0"`); err != nil {
		t.Fatal(err)
	}
	fast := dialJobUnixBrokerForTest(t, socketPath)
	defer fast.Close()
	fastResponse := subscribeJobUnixBroker(t, fast, json.NewDecoder(fast), "fast", "slow-client-fixture", 0)
	if result, ok := fastResponse["result"].(map[string]any); !ok || result["type"] != "accepted" {
		t.Fatalf("fast client response = %#v", fastResponse)
	}

	overLimit := dialJobUnixBrokerForTest(t, socketPath)
	defer overLimit.Close()
	_ = overLimit.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := overLimit.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("connection over the configured limit read error = %v, want EOF", err)
	}

	slowReader := json.NewDecoder(slow)
	parseErrors := 0
	for {
		var message map[string]any
		err := slowReader.Decode(&message)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("slow client decode after timeout: %v", err)
		}
		if failure, ok := message["error"].(map[string]any); !ok || failure["code"] != float64(-32700) {
			t.Fatalf("slow client timeout response = %#v", message)
		}
		parseErrors++
		if parseErrors > 2 {
			t.Fatalf("slow client received %d parse errors before EOF", parseErrors)
		}
	}
	if parseErrors == 0 {
		t.Fatal("slow client received no timeout response before EOF")
	}
}
