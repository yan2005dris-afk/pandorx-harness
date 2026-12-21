//go:build linux || darwin

package broker

import (
	"net"
	"path/filepath"
	"testing"
)

func TestIsListeningDetectsLiveSocket(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "broker.sock")
	if IsListening(socket) {
		t.Fatal("IsListening reported a missing socket as live")
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	if !IsListening(socket) {
		t.Fatal("IsListening did not detect a live socket")
	}
}
