//go:build linux || darwin

package main

import (
	"context"
	"errors"
	"io"
	"os"

	"github.com/spf13/cobra"
)

const (
	jobUnixBrokerMaxConnections = jobSubscriptionBrokerMaxConnections
	jobUnixBrokerReadTimeout    = jobSubscriptionBrokerReadTimeout
	jobUnixBrokerWriteTimeout   = jobSubscriptionBrokerWriteTimeout
)

type jobUnixBrokerLimits = jobSubscriptionBrokerLimits

var defaultJobUnixBrokerLimits = defaultJobSubscriptionBrokerLimits

func newJobUnixBrokerCmd() *cobra.Command {
	var workspace string
	var socketPath string
	cmd := &cobra.Command{
		Use:   "broker",
		Short: "Serve job subscriptions over an explicit local Unix socket",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireParentOrchestrator("job broker"); err != nil {
				return err
			}
			if socketPath == "" {
				return errors.New("job broker: --socket is required")
			}
			dir, err := resolveJobWorkspace(workspace)
			if err != nil {
				return err
			}
			dbPath, err := effectiveWorkerDBPath(dir)
			if err != nil {
				return err
			}
			return serveJobUnixBroker(cmd.Context(), socketPath, dir, dbPath, cmd.ErrOrStderr())
		},
	}
	cmd.Flags().StringVar(&socketPath, "socket", "", "Unix socket path (its parent must be an owned mode-0700 directory)")
	cmd.Flags().StringVar(&workspace, "workspace", "", "project directory (defaults to PANDORX_WORKSPACE, then the current directory)")
	return cmd
}

func serveJobUnixBroker(ctx context.Context, socketPath, workspace, dbPath string, diagnostics io.Writer) error {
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
