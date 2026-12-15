//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"

	"github.com/spf13/cobra"
)

type jobWindowsBrokerLimits = jobSubscriptionBrokerLimits

var defaultJobWindowsBrokerLimits = defaultJobSubscriptionBrokerLimits

func newJobUnixBrokerCmd() *cobra.Command {
	var workspace string
	var pipeName string
	cmd := &cobra.Command{
		Use:   "broker",
		Short: "Serve job subscriptions over an explicit local Windows named pipe",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("job broker"); err != nil {
				return err
			}
			if pipeName == "" {
				return errors.New("job broker: --pipe is required")
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			dbPath, err := effectiveWorkerDBPath(dir)
			if err != nil {
				return err
			}
			return serveJobWindowsBroker(cmd.Context(), pipeName, dir, dbPath, cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringVar(&pipeName, "pipe", "", `Windows named-pipe endpoint (for example \\.\pipe\pandorx-jobs)`)
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	return cmd
}

func serveJobWindowsBroker(ctx context.Context, pipeName, workspace, dbPath string, diagnostics io.Writer) error {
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
