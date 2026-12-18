//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// notifyWorkerShutdownSignals subscribes ch to SIGINT (Ctrl-C) and SIGTERM.
func notifyWorkerShutdownSignals(ch chan<- os.Signal) {
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
}
