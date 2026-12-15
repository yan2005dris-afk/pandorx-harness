//go:build !unix && !windows

package main

import (
	"context"
	"os"
	"os/signal"
)

func workerShutdownSignalContext(parent context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(parent, os.Interrupt)
}
