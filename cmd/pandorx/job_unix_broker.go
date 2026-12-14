//go:build linux || darwin

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/spf13/cobra"
)

const (
	jobUnixBrokerMaxConnections = 8
	jobUnixBrokerReadTimeout    = 30 * time.Second
	jobUnixBrokerWriteTimeout   = 5 * time.Second
)

var defaultJobUnixBrokerLimits = jobUnixBrokerLimits{
	maxConnections: jobUnixBrokerMaxConnections,
	readTimeout:    jobUnixBrokerReadTimeout,
	writeTimeout:   jobUnixBrokerWriteTimeout,
}

type jobUnixBrokerLimits struct {
	maxConnections int
	readTimeout    time.Duration
	writeTimeout   time.Duration
}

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

	var activeMu sync.Mutex
	active := make(map[*net.UnixConn]struct{})
	closeActive := func() {
		activeMu.Lock()
		defer activeMu.Unlock()
		for conn := range active {
			_ = conn.Close()
		}
	}
	stopOnCancel := context.AfterFunc(ctx, func() {
		_ = endpoint.Close()
		closeActive()
	})

	connections := make(chan struct{}, limits.maxConnections)
	var handlers sync.WaitGroup
	var serveErr error
	for {
		conn, acceptErr := endpoint.AcceptUnix()
		if acceptErr != nil {
			if ctx.Err() != nil {
				break
			}
			var opErr *net.OpError
			if !errors.As(acceptErr, &opErr) {
				continue
			}
			serveErr = fmt.Errorf("accept unix broker connection: %w", acceptErr)
			break
		}

		select {
		case connections <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}

		activeMu.Lock()
		if ctx.Err() != nil {
			activeMu.Unlock()
			<-connections
			_ = conn.Close()
			break
		}
		active[conn] = struct{}{}
		handlers.Add(1)
		activeMu.Unlock()

		go func(conn *net.UnixConn) {
			defer handlers.Done()
			defer func() {
				activeMu.Lock()
				delete(active, conn)
				activeMu.Unlock()
				<-connections
				_ = conn.Close()
			}()

			client := &jobUnixBrokerConn{UnixConn: conn, readTimeout: limits.readTimeout, writeTimeout: limits.writeTimeout}
			_ = serveJobStdioWithDB(ctx, client, client, diagnostics, workspace, dbPath)
		}(conn)
	}

	stopOnCancel()
	closeActive()
	handlers.Wait()
	return errors.Join(serveErr, endpoint.Close())
}

type jobUnixBrokerConn struct {
	*net.UnixConn
	readTimeout  time.Duration
	writeTimeout time.Duration
	readFrameSet bool
}

func (c *jobUnixBrokerConn) Read(p []byte) (int, error) {
	if !c.readFrameSet {
		if err := c.UnixConn.SetReadDeadline(time.Now().Add(c.readTimeout)); err != nil {
			return 0, err
		}
		c.readFrameSet = true
	}
	n, err := c.UnixConn.Read(p)
	if bytes.IndexByte(p[:n], '\n') >= 0 {
		c.readFrameSet = false
	}
	return n, err
}

func (c *jobUnixBrokerConn) Write(p []byte) (int, error) {
	if err := c.UnixConn.SetWriteDeadline(time.Now().Add(c.writeTimeout)); err != nil {
		return 0, err
	}
	return c.UnixConn.Write(p)
}
