//go:build linux || darwin

package ipc

import (
	"context"
	"errors"
	"io"
	"os"
)

const (
	jobUnixBrokerMaxConnections = jobSubscriptionBrokerMaxConnections
	jobUnixBrokerReadTimeout    = jobSubscriptionBrokerReadTimeout
	jobUnixBrokerWriteTimeout   = jobSubscriptionBrokerWriteTimeout
)

type jobUnixBrokerLimits = jobSubscriptionBrokerLimits

var defaultJobUnixBrokerLimits = defaultJobSubscriptionBrokerLimits

// ServeUnixBroker serves job subscriptions over an explicit local Unix socket.
func ServeUnixBroker(ctx context.Context, socketPath, workspace, dbPath string, diagnostics io.Writer) error {
	if diagnostics == nil {
		diagnostics = os.Stderr
	}
	return serveJobUnixBrokerWithLimitsAndDiagnostics(ctx, socketPath, workspace, dbPath, defaultJobUnixBrokerLimits, diagnostics)
}

func serveJobUnixBrokerWithLimits(ctx context.Context, socketPath, workspace, dbPath string, limits jobUnixBrokerLimits) error {
	return serveJobUnixBrokerWithLimitsAndDiagnostics(ctx, socketPath, workspace, dbPath, limits, io.Discard)
}

func serveJobUnixBrokerWithLimitsAndDiagnostics(ctx context.Context, socketPath, workspace, dbPath string, limits jobUnixBrokerLimits, diagnostics io.Writer) error {
	if limits.maxConnections <= 0 || limits.readTimeout <= 0 || limits.writeTimeout <= 0 {
		return errors.New("job broker limits must be finite and positive")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	endpoint, err := listenJobUnixEndpoint(socketPath)
	if err != nil {
		return err
	}
	return serveJobSubscriptionBroker(ctx, endpoint, workspace, dbPath, limits, diagnostics)
}
