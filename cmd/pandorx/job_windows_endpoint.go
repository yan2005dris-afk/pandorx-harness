//go:build windows

package main

import (
	"errors"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/ipc"
	"net"
	"os"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	jobWindowsPipeAccessDuplex   = 0x00000003
	jobWindowsPipeFirstInstance  = 0x00080000
	jobWindowsPipeOverlapped     = 0x40000000
	jobWindowsPipeRejectRemote   = 0x00000008
	jobWindowsPipeCreateInstance = 0x00000004
	jobWindowsPipeBufferSize     = 4096
	jobWindowsPipeClientAccess   = windows.FILE_READ_DATA | windows.FILE_WRITE_DATA | windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE
	jobWindowsPipeSlotCount      = 8
)

type jobWindowsEndpoint struct {
	name     string
	slots    [jobWindowsPipeSlotCount]jobWindowsEndpointSlot
	conns    chan net.Conn
	errors   chan error
	done     chan struct{}
	mu       sync.Mutex
	closed   bool
	workers  sync.WaitGroup
	close    sync.Once
	closeErr error
}

type jobWindowsEndpointSlot struct {
	name   string
	handle windows.Handle
	event  windows.Handle
}

type jobWindowsPipeConn struct {
	*os.File
	endpoint *jobWindowsEndpoint
	slot     *jobWindowsEndpointSlot
	name     string
	close    sync.Once
	closeErr error
}

type jobWindowsPipeAddr string

func (jobWindowsPipeAddr) Network() string         { return "windows-named-pipe" }
func (a jobWindowsPipeAddr) String() string        { return string(a) }
func (c *jobWindowsPipeConn) LocalAddr() net.Addr  { return jobWindowsPipeAddr(c.name) }
func (c *jobWindowsPipeConn) RemoteAddr() net.Addr { return jobWindowsPipeAddr("named-pipe-peer") }

func listenJobWindowsEndpoint(name string) (*jobWindowsEndpoint, error) {
	const prefix = `\\.\pipe\`
	if !strings.HasPrefix(name, prefix) || len(name) == len(prefix) || strings.ContainsAny(name[len(prefix):], `/\`) {
		return nil, errors.New("Windows pipe endpoint name must be a single \\\\.\\pipe\\ name")
	}
	endpoint := &jobWindowsEndpoint{
		name:   name,
		conns:  make(chan net.Conn, jobWindowsPipeSlotCount),
		errors: make(chan error, jobWindowsPipeSlotCount),
		done:   make(chan struct{}),
	}
	for i := range endpoint.slots {
		endpoint.slots[i] = jobWindowsEndpointSlot{
			name:   fmt.Sprintf("%s-slot-%02d", name, i),
			handle: windows.InvalidHandle,
			event:  windows.InvalidHandle,
		}
	}
	for i := range endpoint.slots {
		if err := endpoint.startSlot(&endpoint.slots[i]); err != nil {
			_ = endpoint.Close()
			return nil, fmt.Errorf("create Windows pipe slot %02d: %w", i, err)
		}
	}
	return endpoint, nil
}

func (e *jobWindowsEndpoint) startSlot(slot *jobWindowsEndpointSlot) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return net.ErrClosed
	}
	handle, event, err := createJobWindowsPipe(slot.name)
	if err != nil {
		return err
	}
	slot.handle, slot.event = handle, event
	e.workers.Add(1)
	go e.acceptSlot(slot, handle, event)
	return nil
}

func createJobWindowsPipe(name string) (windows.Handle, windows.Handle, error) {
	sid, err := ipc.CursorUserSID()
	if err != nil {
		return windows.InvalidHandle, windows.InvalidHandle, err
	}
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("O:%sD:P(A;;0x%08X;;;%s)", sid.String(), jobWindowsPipeClientAccess, sid.String()))
	if err != nil {
		return windows.InvalidHandle, windows.InvalidHandle, fmt.Errorf("build named-pipe security descriptor: %w", err)
	}
	pipeName, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, windows.InvalidHandle, err
	}
	security := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	handle, err := windows.CreateNamedPipe(pipeName, jobWindowsPipeAccessDuplex|jobWindowsPipeFirstInstance|jobWindowsPipeOverlapped, jobWindowsPipeRejectRemote, 1, jobWindowsPipeBufferSize, jobWindowsPipeBufferSize, 0, security)
	if err != nil {
		return windows.InvalidHandle, windows.InvalidHandle, err
	}
	if err := verifyJobWindowsPipeSecurity(handle, sid); err != nil {
		_ = windows.CloseHandle(handle)
		return windows.InvalidHandle, windows.InvalidHandle, fmt.Errorf("verify named-pipe owner and DACL: %w", err)
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return windows.InvalidHandle, windows.InvalidHandle, fmt.Errorf("create named-pipe connection event: %w", err)
	}
	return handle, event, nil
}

func verifyJobWindowsPipeSecurity(handle windows.Handle, expected *windows.SID) error {
	sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, defaulted, err := sd.Owner()
	if err != nil || defaulted || owner == nil || !owner.Equals(expected) {
		return fmt.Errorf("named-pipe owner does not match the current account: %v", err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		return fmt.Errorf("named-pipe DACL is not protected: %v", err)
	}
	dacl, defaulted, err := sd.DACL()
	if err != nil || defaulted || dacl == nil || dacl.AceCount != 1 {
		return fmt.Errorf("named-pipe DACL is missing, defaulted, or unexpected: %v", err)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		return err
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags != 0 || ace.Mask != jobWindowsPipeClientAccess || ace.Mask&(jobWindowsPipeCreateInstance|windows.FILE_APPEND_DATA|windows.GENERIC_WRITE) != 0 {
		return fmt.Errorf("unexpected named-pipe client rights %#x", ace.Mask)
	}
	if !(*windows.SID)(unsafe.Pointer(&ace.SidStart)).Equals(expected) {
		return errors.New("named-pipe DACL grants a different account")
	}
	return nil
}

func (e *jobWindowsEndpoint) acceptSlot(slot *jobWindowsEndpointSlot, handle, event windows.Handle) {
	defer e.workers.Done()
	overlapped := &windows.Overlapped{HEvent: event}
	err := windows.ConnectNamedPipe(handle, overlapped)
	if errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		err = nil
	} else if errors.Is(err, windows.ERROR_IO_PENDING) {
		select {
		case <-e.done:
			_ = windows.CancelIoEx(handle, nil)
			_ = windows.SetEvent(event)
		default:
		}
		var result uint32
		if wait, waitErr := windows.WaitForSingleObject(event, windows.INFINITE); waitErr != nil {
			err = waitErr
		} else if wait != windows.WAIT_OBJECT_0 {
			err = fmt.Errorf("wait for named-pipe connection returned %#x", wait)
		} else {
			if err = windows.ResetEvent(event); err == nil {
				err = windows.GetOverlappedResult(handle, overlapped, &result, true)
			}
		}
	}
	if err != nil {
		e.failSlot(slot, handle, event, err)
		return
	}
	file := os.NewFile(uintptr(handle), slot.name)
	if file == nil {
		e.failSlot(slot, handle, event, errors.New("wrap connected named-pipe handle"))
		return
	}
	e.mu.Lock()
	closed := e.closed
	if slot.handle == handle {
		slot.handle, slot.event = windows.InvalidHandle, windows.InvalidHandle
	}
	e.mu.Unlock()
	_ = windows.CloseHandle(event)
	if closed {
		_ = file.Close()
		return
	}
	conn := &jobWindowsPipeConn{File: file, endpoint: e, slot: slot, name: slot.name}
	select {
	case e.conns <- conn:
	case <-e.done:
		_ = conn.Close()
	}
}

func (e *jobWindowsEndpoint) failSlot(slot *jobWindowsEndpointSlot, handle, event windows.Handle, err error) {
	e.mu.Lock()
	closed := e.closed
	if slot.handle == handle {
		slot.handle, slot.event = windows.InvalidHandle, windows.InvalidHandle
	}
	e.mu.Unlock()
	_ = windows.CloseHandle(handle)
	_ = windows.CloseHandle(event)
	if !closed {
		select {
		case e.errors <- fmt.Errorf("named-pipe slot %q failed: %w", slot.name, err):
		case <-e.done:
		}
	}
}

func (c *jobWindowsPipeConn) Close() error {
	c.close.Do(func() {
		c.closeErr = c.File.Close()
		if err := c.endpoint.startSlot(c.slot); err != nil && !errors.Is(err, net.ErrClosed) {
			c.closeErr = errors.Join(c.closeErr, fmt.Errorf("recreate named-pipe slot %q: %w", c.name, err))
		}
	})
	return c.closeErr
}

func (e *jobWindowsEndpoint) Accept() (net.Conn, error) {
	if e == nil {
		return nil, net.ErrClosed
	}
	select {
	case <-e.done:
		return nil, net.ErrClosed
	default:
	}
	select {
	case conn := <-e.conns:
		select {
		case <-e.done:
			_ = conn.Close()
			return nil, net.ErrClosed
		default:
			return conn, nil
		}
	case err := <-e.errors:
		return nil, err
	case <-e.done:
		return nil, net.ErrClosed
	}
}

func (e *jobWindowsEndpoint) Addr() net.Addr {
	if e == nil {
		return nil
	}
	return jobWindowsPipeAddr(e.name)
}

func (e *jobWindowsEndpoint) Close() error {
	if e == nil {
		return nil
	}
	e.close.Do(func() {
		e.mu.Lock()
		e.closed = true
		close(e.done)
		for i := range e.slots {
			if handle := e.slots[i].handle; handle != windows.InvalidHandle {
				_ = windows.CancelIoEx(handle, nil)
				// Wake the accept worker so it can wait for cancellation completion.
				_ = windows.SetEvent(e.slots[i].event)
			}
		}
		e.mu.Unlock()
		e.workers.Wait()
	drain:
		for {
			select {
			case conn := <-e.conns:
				_ = conn.Close()
			default:
				break drain
			}
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		for i := range e.slots {
			if handle := e.slots[i].handle; handle != windows.InvalidHandle {
				e.closeErr = errors.Join(e.closeErr, windows.CloseHandle(handle))
				e.slots[i].handle = windows.InvalidHandle
			}
			if event := e.slots[i].event; event != windows.InvalidHandle {
				e.closeErr = errors.Join(e.closeErr, windows.CloseHandle(event))
				e.slots[i].event = windows.InvalidHandle
			}
		}
	})
	return e.closeErr
}

var _ net.Listener = (*jobWindowsEndpoint)(nil)
var _ net.Conn = (*jobWindowsPipeConn)(nil)
