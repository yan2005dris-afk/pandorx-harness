package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

const (
	jobSubscriptionBrokerMaxConnections = 8
	jobSubscriptionBrokerReadTimeout    = 30 * time.Second
	jobSubscriptionBrokerWriteTimeout   = 5 * time.Second
)

var defaultJobSubscriptionBrokerLimits = jobSubscriptionBrokerLimits{
	maxConnections: jobSubscriptionBrokerMaxConnections,
	readTimeout:    jobSubscriptionBrokerReadTimeout,
	writeTimeout:   jobSubscriptionBrokerWriteTimeout,
}

type jobSubscriptionBrokerLimits struct {
	maxConnections int
	readTimeout    time.Duration
	writeTimeout   time.Duration
}

func serveJobSubscriptionBroker(ctx context.Context, listener net.Listener, workspace, dbPath string, limits jobSubscriptionBrokerLimits, diagnostics io.Writer) error {
	if limits.maxConnections <= 0 || limits.readTimeout <= 0 || limits.writeTimeout <= 0 {
		return errors.New("job broker limits must be finite and positive")
	}
	if listener == nil {
		return errors.New("job broker listener is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if diagnostics == nil {
		diagnostics = io.Discard
	}

	var activeMu sync.Mutex
	active := make(map[net.Conn]struct{})
	closeActive := func() {
		activeMu.Lock()
		defer activeMu.Unlock()
		for conn := range active {
			_ = conn.Close()
		}
	}
	var listenerCloseOnce sync.Once
	var listenerCloseErr error
	closeListener := func() {
		listenerCloseOnce.Do(func() { listenerCloseErr = listener.Close() })
	}
	stopOnCancel := context.AfterFunc(ctx, func() {
		closeListener()
		closeActive()
	})

	connections := make(chan struct{}, limits.maxConnections)
	var handlers sync.WaitGroup
	var serveErr error
	for {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			if ctx.Err() != nil {
				break
			}
			var opErr *net.OpError
			if !errors.As(acceptErr, &opErr) {
				continue
			}
			serveErr = fmt.Errorf("accept job broker connection: %w", acceptErr)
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

		go func(conn net.Conn) {
			defer handlers.Done()
			defer func() {
				activeMu.Lock()
				delete(active, conn)
				activeMu.Unlock()
				<-connections
				_ = conn.Close()
			}()

			client := &jobSubscriptionBrokerConn{Conn: conn, readTimeout: limits.readTimeout, writeTimeout: limits.writeTimeout}
			_ = serveJobStdioWithDB(ctx, client, client, diagnostics, workspace, dbPath, project.AnswerSurfaceBroker)
		}(conn)
	}

	stopOnCancel()
	closeListener()
	closeActive()
	handlers.Wait()
	return errors.Join(serveErr, listenerCloseErr)
}

type jobSubscriptionBrokerConn struct {
	net.Conn
	readTimeout  time.Duration
	writeTimeout time.Duration
	readFrameSet bool
}

func (c *jobSubscriptionBrokerConn) Read(p []byte) (int, error) {
	if !c.readFrameSet {
		if err := c.Conn.SetReadDeadline(time.Now().Add(c.readTimeout)); err != nil {
			return 0, err
		}
		c.readFrameSet = true
	}
	n, err := c.Conn.Read(p)
	if bytes.IndexByte(p[:n], '\n') >= 0 {
		c.readFrameSet = false
	}
	return n, err
}

func (c *jobSubscriptionBrokerConn) Write(p []byte) (int, error) {
	if err := c.Conn.SetWriteDeadline(time.Now().Add(c.writeTimeout)); err != nil {
		return 0, err
	}
	return c.Conn.Write(p)
}
