package main

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/yan2005dris-afk/pandorx/pkg/broker"
)

// brokerRuntime owns the in-process broker started for one workspace. A broker
// already listening on the conventional socket is reused, never duplicated.
type brokerRuntime struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	socket string
}

// Ensure starts the broker on socketPath unless one is already listening.
// It returns "reused" or "started".
func (r *brokerRuntime) Ensure(socketPath, workspace, dbPath string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if broker.IsListening(socketPath) {
		return "reused", nil
	}
	if r.cancel != nil && r.socket == socketPath {
		return "started", nil
	}
	r.stopLocked()
	if _, err := broker.EnsureRuntimeDir(socketPath); err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		if err := broker.Serve(ctx, socketPath, workspace, dbPath); err != nil && ctx.Err() == nil {
			log.Printf("studio broker: %v", err)
		}
	}()
	r.cancel, r.socket = cancel, socketPath
	for attempt := 0; attempt < 150; attempt++ {
		if broker.IsListening(socketPath) {
			return "started", nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.stopLocked()
	return "", errors.New("broker did not start listening")
}

// Stop ends the broker started here; a reused broker is left running.
func (r *brokerRuntime) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stopLocked()
}

func (r *brokerRuntime) stopLocked() {
	if r.cancel != nil {
		r.cancel()
	}
	r.cancel, r.socket = nil, ""
}
