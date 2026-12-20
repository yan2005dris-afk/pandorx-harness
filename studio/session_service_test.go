package main

import (
	"bufio"
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"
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
