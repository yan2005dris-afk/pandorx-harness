//go:build windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
)

type jobWindowsBrokerLimits = jobSubscriptionBrokerLimits

var defaultJobWindowsBrokerLimits = defaultJobSubscriptionBrokerLimits

// ServeWindowsBroker serves job subscriptions over an explicit local Windows named pipe.
func ServeWindowsBroker(ctx context.Context, pipeName, workspace, dbPath string, diagnostics io.Writer) error {
	if diagnostics == nil {
		diagnostics = os.Stderr
	}
	return serveJobWindowsBrokerWithLimits(ctx, pipeName, workspace, dbPath, defaultJobWindowsBrokerLimits, diagnostics)
}

func serveJobWindowsBrokerWithLimits(ctx context.Context, pipeName, workspace, dbPath string, limits jobWindowsBrokerLimits, diagnostics io.Writer) error {
	if limits.maxConnections <= 0 || limits.readTimeout <= 0 || limits.writeTimeout <= 0 {
		return errors.New("job broker limits must be finite and positive")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	endpoint, err := listenJobWindowsEndpoint(pipeName)
	if err != nil {
		return err
	}
	return serveJobSubscriptionBroker(ctx, &jobWindowsListener{jobWindowsEndpoint: endpoint}, workspace, dbPath, limits, diagnostics)
}

type jobWindowsListener struct{ *jobWindowsEndpoint }

func (l *jobWindowsListener) Accept() (net.Conn, error) {
	conn, err := l.jobWindowsEndpoint.Accept()
	if err == nil || errors.Is(err, net.ErrClosed) {
		return conn, err
	}
	return nil, &net.OpError{Op: "accept", Net: "windows-named-pipe", Err: fmt.Errorf("accept Windows job pipe: %w", err)}
}
