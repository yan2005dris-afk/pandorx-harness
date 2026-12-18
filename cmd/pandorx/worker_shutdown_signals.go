package main

import (
	"context"
	"os"
	"os/signal"
	"sync"
)

// workerShutdownSignals is the two-stage shutdown input of the continuous
// worker: Drain is canceled by the first SIGINT/SIGTERM and stops new claims;
// Force is canceled by the second and cancels active runs. Neither stage exits
// the process, so terminal persistence and cleanup still run.
type workerShutdownSignals struct {
	Drain context.Context
	Force context.Context
	stop  func()
}

// Stop releases the OS subscription and joins the signal goroutine. It is
// idempotent.
func (s workerShutdownSignals) Stop() { s.stop() }

// workerShutdownSignalContext subscribes the worker to the shutdown signals of
// the platform.
func workerShutdownSignalContext(parent context.Context) workerShutdownSignals {
	signals := make(chan os.Signal, 2)
	notifyWorkerShutdownSignals(signals)
	return newWorkerShutdownSignals(parent, signals, func() { signal.Stop(signals) })
}

// newWorkerShutdownSignals is the policy core, independent of the OS: signals
// is any source of shutdown notifications and unregister releases it. The
// first notification cancels Drain, the second cancels Force, and stop joins
// the goroutine before canceling both contexts.
func newWorkerShutdownSignals(parent context.Context, signals <-chan os.Signal, unregister func()) workerShutdownSignals {
	drain, cancelDrain := context.WithCancel(parent)
	force, cancelForce := context.WithCancel(parent)
	stopped := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-parent.Done():
			return
		case <-stopped:
			return
		case <-signals:
			cancelDrain()
		}
		select {
		case <-parent.Done():
		case <-stopped:
		case <-signals:
			cancelForce()
		}
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			if unregister != nil {
				unregister()
			}
			close(stopped)
			<-done
			cancelDrain()
			cancelForce()
		})
	}
	return workerShutdownSignals{Drain: drain, Force: force, stop: stop}
}
