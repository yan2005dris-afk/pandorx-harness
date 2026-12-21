//go:build !linux && !darwin

package broker

import (
	"context"
	"errors"
)

// Serve is not available on this platform: the local broker speaks Unix
// sockets only.
func Serve(ctx context.Context, socketPath, workspace, dbPath string) error {
	return errors.New("broker: only supported on linux and darwin")
}

// IsListening is always false on platforms without the local broker.
func IsListening(socketPath string) bool { return false }
