//go:build windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	ipcclient "github.com/yan2005dris-afk/pandorx/pkg/ipc"
	"golang.org/x/sys/windows"
)

const jobWindowsClientProtocol = ipcclient.Protocol

type jobWindowsClient struct {
	*ipcclient.Client
	endpoint string
	jobID    string
	store    *ipcclient.FileCursorStore

	mu          sync.Mutex
	runCancel   context.CancelFunc
	terminalErr error
}

type jobWindowsClientConn struct {
	*os.File
	name string
}

func (c *jobWindowsClientConn) LocalAddr() net.Addr  { return jobWindowsPipeAddr("named-pipe-client") }
func (c *jobWindowsClientConn) RemoteAddr() net.Addr { return jobWindowsPipeAddr(c.name) }

func newJobWindowsClient(endpoint, workspace, dbPath, jobID string, consume func(context.Context, project.DelegateJobEvent) error) (*jobWindowsClient, error) {
	if !validJobWindowsPipeName(endpoint) || jobID == "" {
		return nil, fmt.Errorf("job Windows client requires a named-pipe endpoint and job id")
	}
	store, err := ipcclient.NewCursorStore(workspace, dbPath, jobID, jobWindowsClientProtocol+"/1", "job_id")
	if err != nil {
		return nil, err
	}
	client := &jobWindowsClient{endpoint: endpoint, jobID: jobID, store: store}
	client.Client = &ipcclient.Client{
		Dial:    client.dial,
		JobID:   jobID,
		Store:   store,
		Consume: consume,
	}
	return client, nil
}

func (c *jobWindowsClient) Run(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	c.mu.Lock()
	if c.runCancel != nil {
		c.mu.Unlock()
		cancel()
		return errors.New("job Windows client is already running")
	}
	c.runCancel, c.terminalErr = cancel, nil
	c.mu.Unlock()
	err := c.Client.Run(runCtx)
	c.mu.Lock()
	terminalErr := c.terminalErr
	c.runCancel, c.terminalErr = nil, nil
	c.mu.Unlock()
	cancel()
	if terminalErr != nil {
		return terminalErr
	}
	return err
}

func (c *jobWindowsClient) dial(ctx context.Context) (net.Conn, error) {
	conn, err := dialJobWindowsClientPipe(ctx, c.endpoint)
	var permanent *ipcclient.PermanentError
	if errors.As(err, &permanent) {
		c.mu.Lock()
		if c.terminalErr == nil {
			c.terminalErr = err
			if c.runCancel != nil {
				c.runCancel()
			}
		}
		c.mu.Unlock()
	}
	return conn, err
}

func dialJobWindowsClientPipe(ctx context.Context, endpoint string) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !validJobWindowsPipeName(endpoint) {
		return nil, ipcclient.NewPermanentError(fmt.Errorf("invalid Windows job pipe endpoint"))
	}
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		expectedSID, err := ipcclient.CursorUserSID()
		if err != nil {
			return nil, ipcclient.NewPermanentError(err)
		}
		for i := 0; i < jobWindowsPipeSlotCount; i++ {
			name := fmt.Sprintf("%s-slot-%02d", endpoint, i)
			pipeName, err := windows.UTF16PtrFromString(name)
			if err != nil {
				return nil, ipcclient.NewPermanentError(err)
			}
			handle, err := windows.CreateFile(pipeName, jobWindowsPipeClientAccess|windows.READ_CONTROL, 0, nil, windows.OPEN_EXISTING, jobWindowsPipeOverlapped, 0)
			if err != nil {
				if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PIPE_BUSY) {
					continue
				}
				return nil, ipcclient.NewPermanentError(fmt.Errorf("open Windows job pipe %q: %w", name, err))
			}
			file := os.NewFile(uintptr(handle), name)
			if file == nil {
				_ = windows.CloseHandle(handle)
				return nil, ipcclient.NewPermanentError(fmt.Errorf("wrap Windows job pipe handle"))
			}
			if err := verifyJobWindowsPipeSecurity(handle, expectedSID); err != nil {
				_ = file.Close()
				return nil, ipcclient.NewPermanentError(err)
			}
			if err := ctx.Err(); err != nil {
				_ = file.Close()
				return nil, err
			}
			return &jobWindowsClientConn{File: file, name: name}, nil
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil, ctx.Err()
		case <-timer.C:
		}
		if backoff < 2*time.Second {
			backoff *= 2
		}
	}
	return nil, ctx.Err()
}

func validJobWindowsPipeName(name string) bool {
	const prefix = `\\.\pipe\`
	return strings.HasPrefix(name, prefix) && len(name) > len(prefix) && !strings.ContainsAny(name[len(prefix):], `/\`)
}

var _ net.Conn = (*jobWindowsClientConn)(nil)
