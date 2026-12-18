//go:build !unix && !windows

package main

import (
	"os"
	"os/signal"
)

// notifyWorkerShutdownSignals subscribes ch to the interruption signal.
func notifyWorkerShutdownSignals(ch chan<- os.Signal) {
	signal.Notify(ch, os.Interrupt)
}
