package main

import (
	"context"
	"testing"
	"time"
)

func TestWorkerShutdownSignalContextInheritsParentCancellation(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	ctx, stop := workerShutdownSignalContext(parent)
	t.Cleanup(stop)
	cancelParent()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("worker shutdown context did not inherit parent cancellation")
	}
}
