//go:build unix

package main

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"
)

// TestWorkerShutdownSignalContextReceivesSIGTERM proves the platform
// subscription forwards a real SIGTERM to the drain stage.
func TestWorkerShutdownSignalContextReceivesSIGTERM(t *testing.T) {
	shutdown := workerShutdownSignalContext(context.Background())
	t.Cleanup(shutdown.Stop)
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatalf("find current process: %v", err)
	}
	if err := process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM to current process: %v", err)
	}
	select {
	case <-shutdown.Drain.Done():
	case <-time.After(time.Second):
		t.Fatal("worker shutdown context did not receive SIGTERM")
	}
	if shutdown.Force.Err() != nil {
		t.Fatal("one SIGTERM canceled active runs")
	}
}
