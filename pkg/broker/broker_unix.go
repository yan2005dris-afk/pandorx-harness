//go:build linux || darwin

package broker

import (
	"context"
	"net"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/ipc"
)

// Serve runs the job broker on socketPath until ctx is cancelled. The socket's
// parent directory must be private (see EnsureRuntimeDir).
func Serve(ctx context.Context, socketPath, workspace, dbPath string) error {
	return ipc.ServeUnixBroker(ctx, socketPath, workspace, dbPath, nil)
}

// IsListening reports whether a broker already accepts connections on
// socketPath. A stale socket file reports false.
func IsListening(socketPath string) bool {
	if socketPath == "" {
		return false
	}
	conn, err := net.DialTimeout("unix", socketPath, 200*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
