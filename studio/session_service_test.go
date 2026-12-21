package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"testing"
	"time"

	ipc "github.com/yan2005dris-afk/pandorx/pkg/ipc"
)

// TestSessionServiceStartsReadsAndStops proves the Wails binding stays a thin
// shell over the tested IPC session: it starts one stream, exposes a stale
// snapshot while the broker is silent and stops it; a second Start while it
// runs is a no-op.
func TestSessionServiceStartsReadsAndStops(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	service := NewSessionService()
	service.dial = func(context.Context, string) (net.Conn, error) { return clientConn, nil }

	requestRead := make(chan struct{})
	go func() {
		defer func() { _ = serverConn.Close() }()
		scanner := bufio.NewScanner(serverConn)
		if scanner.Scan() {
			close(requestRead)
		}
		for scanner.Scan() {
		}
	}()

	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	if err := service.Start("binding-job", "/tmp/pandorx.sock", workspace, dbPath); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer service.Stop()
	select {
	case <-requestRead:
	case <-time.After(3 * time.Second):
		t.Fatal("the session did not write its subscription request")
	}
	if err := service.Start("binding-job", "/tmp/pandorx.sock", workspace, dbPath); err != nil {
		t.Fatalf("second Start = %v, want a no-op", err)
	}
	if got := service.Snapshot(); got.JobID != "binding-job" || got.State != "stale" || !got.Stale {
		t.Fatalf("snapshot = %+v, want the binding job stale while the broker is silent", got)
	}
	service.Stop()
	if got := service.Snapshot().State; got != "idle" {
		t.Fatalf("state after Stop = %q, want idle", got)
	}
}

// TestSessionServiceProxiesStudioRequests proves the Wails binding adds no
// logic: the Studio reads and the review decision travel over the IPC session.
func TestSessionServiceProxiesStudioRequests(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	service := NewSessionService()
	service.dial = func(context.Context, string) (net.Conn, error) { return clientConn, nil }
	go func() {
		defer func() { _ = serverConn.Close() }()
		scanner := bufio.NewScanner(serverConn)
		encoder := json.NewEncoder(serverConn)
		for scanner.Scan() {
			var frame struct {
				ID     any    `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(scanner.Bytes(), &frame) != nil {
				return
			}
			result := any(map[string]any{"protocol": "pandorx.job-subscription", "version": 1, "type": "accepted",
				"request_id": frame.ID, "subscription_id": "sub-fake", "job_id": "binding-job", "after_cursor": 0})
			switch frame.Method {
			case "tasks/list":
				result = map[string]any{"schema": "pandorx.studio.task_list/v1", "tasks": []any{}}
			case "jobs/review":
				result = map[string]any{"schema": "pandorx.studio.review_decision_result/v1", "accepted": true,
					"transition": map[string]any{"confirmed": false, "lineage_state": "awaiting_review_approval"}}
			}
			if encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": frame.ID, "result": result}) != nil {
				return
			}
		}
	}()

	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	if err := service.Start("binding-job", "/tmp/pandorx.sock", workspace, dbPath); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer service.Stop()
	for deadline := time.Now().Add(3 * time.Second); service.Snapshot().State != ipc.StateConnected; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the session never connected")
		}
	}
	if list, err := service.Tasks(""); err != nil || list.Schema != "pandorx.studio.task_list/v1" {
		t.Fatalf("Tasks = %+v, %v", list, err)
	}
	if review, err := service.ReviewJob(ipc.ReviewDecisionRequest{Decision: "reject"}); err != nil || !review.Accepted || review.Transition.Confirmed {
		t.Fatalf("ReviewJob = %+v, %v", review, err)
	}
}
