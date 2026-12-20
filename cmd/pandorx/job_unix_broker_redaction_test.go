//go:build linux || darwin

package main

import (
	"bufio"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestJobUnixBrokerStreamsNoPrivateJobContent is A49.2: the broker only
// streams the event allowlist, never the private task or question of the job.
// That a read-only client cannot mutate it is covered by
// TestJobUnixBrokerStreamsEventsAndEOFDoesNotMutateJob.
func TestJobUnixBrokerStreamsNoPrivateJobContent(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workspace + "/.pandorx/pandorx.db"
	const privateTask = "synthetic private task"
	const privateQuestion = "Synthetic current question"
	seedNeedsInputJob(t, dbPath, "unix-broker-private", privateQuestion)

	socketPath := startJobUnixBrokerForTest(t, workspace, dbPath, defaultJobUnixBrokerLimits)
	conn := dialJobUnixBrokerForTest(t, socketPath)
	defer func() { _ = conn.Close() }()
	writeJobUnixBrokerRequest(t, conn, "subscribe-private", "jobs/subscribe", map[string]any{
		"protocol": "pandorx.job-subscription", "version": 1, "type": "subscribe",
		"request_id": "subscribe-private", "job_id": "unix-broker-private", "after_cursor": 0,
	})
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}

	scanner := bufio.NewScanner(conn)
	var lines []string
	for len(lines) < 4 && scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	if len(lines) < 4 {
		t.Fatalf("broker streamed %d messages, want accepted plus three events: %v", len(lines), lines)
	}
	joined := strings.Join(lines, "\n")
	for _, private := range []string{privateTask, privateQuestion} {
		if strings.Contains(joined, private) {
			t.Errorf("the broker streamed private content %q:\n%s", private, joined)
		}
	}

	var checkpoint map[string]any
	for _, line := range lines {
		var message map[string]any
		if err := json.Unmarshal([]byte(line), &message); err != nil {
			t.Fatalf("decode broker message %q: %v", line, err)
		}
		params, ok := message["params"].(map[string]any)
		if !ok {
			continue
		}
		if event, ok := params["event"].(map[string]any); ok {
			checkpoint = event
		}
	}
	if checkpoint == nil || checkpoint["state"] != "needs_input" || checkpoint["job_id"] != "unix-broker-private" {
		t.Fatalf("last event = %#v, want the needs_input checkpoint of the job", checkpoint)
	}
}
