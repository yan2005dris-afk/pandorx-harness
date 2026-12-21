package main

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBrokerRuntimeReusesListeningSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets")
	}
	socket := filepath.Join(t.TempDir(), "run", "broker.sock")
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	r := &brokerRuntime{}
	state, err := r.Ensure(socket, t.TempDir(), filepath.Join(t.TempDir(), "pandorx.db"))
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if state != "reused" {
		t.Errorf("state = %q, want reused", state)
	}
}
