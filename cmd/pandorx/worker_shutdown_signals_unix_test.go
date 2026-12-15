//go:build unix

package main

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestWorkerShutdownSignalContextReceivesSIGTERM(t *testing.T) {
	ctx, stop := workerShutdownSignalContext(context.Background())
	t.Cleanup(stop)
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatalf("find current process: %v", err)
	}
	if err := process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM to current process: %v", err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("worker shutdown context did not receive SIGTERM")
	}
}
