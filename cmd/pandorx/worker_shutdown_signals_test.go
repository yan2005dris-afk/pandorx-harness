package main

import (
	"context"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// requireNoGoroutineLeak waits for the goroutine count to return to its
// starting point. The repository has no goleak dependency, so this is the
// bounded-retry helper the convergence plan allows.
func requireNoGoroutineLeak(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		after := runtime.NumGoroutine()
		if after <= before {
			return
		}
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<20)
			n := runtime.Stack(buf, true)
			t.Fatalf("goroutines leaked: before=%d after=%d\n%s", before, after, buf[:n])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func isDone(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}

// TestWorkerShutdownSignalsFirstDrainsSecondForces pins the two-stage policy:
// the first signal only cancels the drain context, the second cancels runs.
func TestWorkerShutdownSignalsFirstDrainsSecondForces(t *testing.T) {
	before := runtime.NumGoroutine()
	signals := make(chan os.Signal, 2)
	shutdown := newWorkerShutdownSignals(context.Background(), signals, nil)
	defer shutdown.Stop()

	signals <- syscall.SIGTERM
	waitFor(t, func() bool { return isDone(shutdown.Drain) }, "first signal did not cancel the drain context")
	if isDone(shutdown.Force) {
		t.Fatal("first signal canceled active runs")
	}

	signals <- syscall.SIGINT
	waitFor(t, func() bool { return isDone(shutdown.Force) }, "second signal did not cancel active runs")
	shutdown.Stop()
	requireNoGoroutineLeak(t, before)
}

// TestWorkerShutdownSignalsInheritsParentCancellation proves the parent
// context still ends both stages.
func TestWorkerShutdownSignalsInheritsParentCancellation(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	shutdown := newWorkerShutdownSignals(parent, make(chan os.Signal), nil)
	defer shutdown.Stop()
	cancelParent()
	waitFor(t, func() bool { return isDone(shutdown.Drain) && isDone(shutdown.Force) }, "parent cancellation did not propagate")
}

// TestWorkerShutdownSignalsStopJoinsGoroutine proves Stop is idempotent and
// leaves no signal goroutine behind.
func TestWorkerShutdownSignalsStopJoinsGoroutine(t *testing.T) {
	before := runtime.NumGoroutine()
	shutdown := newWorkerShutdownSignals(context.Background(), make(chan os.Signal), nil)
	shutdown.Stop()
	shutdown.Stop()
	requireNoGoroutineLeak(t, before)
}

func waitFor(t *testing.T, condition func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal(message)
		}
		time.Sleep(time.Millisecond)
	}
}
