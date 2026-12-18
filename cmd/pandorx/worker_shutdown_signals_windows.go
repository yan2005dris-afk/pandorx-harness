//go:build windows

package main

import (
	"os"
	"os/signal"
)

// notifyWorkerShutdownSignals subscribes ch to the console interruption.
func notifyWorkerShutdownSignals(ch chan<- os.Signal) {
	signal.Notify(ch, os.Interrupt)
}
