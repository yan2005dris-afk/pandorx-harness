//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestJobWindowsIPCEndpointEightExclusiveSlotsAndSecurity(t *testing.T) {
	endpoint := newTestJobWindowsEndpoint(t)
	defer endpoint.Close()
	if len(endpoint.slots) != 8 {
		t.Fatalf("slot count = %d, want 8", len(endpoint.slots))
	}
	sid, err := jobCursorUserSID()
	if err != nil {
		t.Fatal(err)
	}
	for i := range endpoint.slots {
		slot := &endpoint.slots[i]
		if err := verifyJobWindowsPipeSecurity(slot.handle, sid); err != nil {
			t.Fatalf("slot %02d security: %v", i, err)
		}
		var flags, outSize, inSize, maxInstances uint32
		if err := windows.GetNamedPipeInfo(slot.handle, &flags, &outSize, &inSize, &maxInstances); err != nil {
			t.Fatalf("inspect slot %02d: %v", i, err)
		}
		if maxInstances != 1 {
			t.Fatalf("slot %02d max instances = %d, want 1", i, maxInstances)
		}
		name, err := windows.UTF16PtrFromString(slot.name)
		if err != nil {
			t.Fatal(err)
		}
		collision, err := windows.CreateNamedPipe(name, jobWindowsPipeAccessDuplex|jobWindowsPipeOverlapped|jobWindowsPipeFirstInstance, jobWindowsPipeRejectRemote, 1, jobWindowsPipeBufferSize, jobWindowsPipeBufferSize, 0, nil)
		if err == nil {
			_ = windows.CloseHandle(collision)
			t.Fatalf("first-instance flag accepted occupied slot %02d", i)
		}
		additional, err := windows.CreateNamedPipe(name, jobWindowsPipeAccessDuplex|jobWindowsPipeOverlapped, jobWindowsPipeRejectRemote, 1, jobWindowsPipeBufferSize, jobWindowsPipeBufferSize, 0, nil)
		if err == nil {
			_ = windows.CloseHandle(additional)
			t.Fatalf("DACL allowed additional instance for slot %02d", i)
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			t.Fatalf("additional instance error = %v, want ERROR_ACCESS_DENIED", err)
		}
	}
	clients := make([]*os.File, len(endpoint.slots))
	servers := make([]net.Conn, len(endpoint.slots))
	for i := range endpoint.slots {
		clients[i] = dialJobWindowsPipe(t, endpoint.slots[i].name)
		servers[i], err = endpoint.Accept()
		if err != nil {
			t.Fatalf("accept slot %02d: %v", i, err)
		}
		if servers[i].LocalAddr().String() != endpoint.slots[i].name {
			t.Fatalf("accepted slot = %q, want %q", servers[i].LocalAddr(), endpoint.slots[i].name)
		}
	}
	for i := range clients {
		_ = clients[i].Close()
		_ = servers[i].Close()
	}
}

func TestJobWindowsIPCEndpointRoundTripDeadlineCloseAndRecreate(t *testing.T) {
	endpoint := newTestJobWindowsEndpoint(t)
	defer endpoint.Close()
	slotName := endpoint.slots[0].name
	for attempt := 0; attempt < 2; attempt++ {
		client := dialJobWindowsPipe(t, slotName)
		server, err := endpoint.Accept()
		if err != nil {
			_ = client.Close()
			t.Fatal(err)
		}
		if attempt == 0 {
			if _, err := client.Write([]byte("ping")); err != nil {
				t.Fatal(err)
			}
			got := make([]byte, 4)
			if _, err := io.ReadFull(server, got); err != nil || string(got) != "ping" {
				t.Fatalf("server read = %q, %v", got, err)
			}
			if _, err := server.Write([]byte("pong")); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(client, got); err != nil || string(got) != "pong" {
				t.Fatalf("client read = %q, %v", got, err)
			}
			if err := server.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
				t.Fatalf("set read deadline: %v", err)
			}
			if n, err := server.Read(make([]byte, 1)); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("deadline read = %d, %v", n, err)
			}
		}
		if err := client.Close(); err != nil {
			t.Fatal(err)
		}
		if err := server.Close(); err != nil {
			t.Fatalf("close accepted connection: %v", err)
		}
	}
	accepted := make(chan error, 1)
	go func() {
		_, err := endpoint.Accept()
		accepted <- err
	}()
	if err := endpoint.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-accepted:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("Accept after close = %v, want net.ErrClosed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not unblock Accept")
	}
}

func TestJobWindowsIPCEndpointRejectsRemoteUNCToLoopback(t *testing.T) {
	endpoint := newTestJobWindowsEndpoint(t)
	defer endpoint.Close()
	name := endpoint.slots[0].name
	base := strings.TrimPrefix(name, `\\.\pipe\`)
	remote, err := windows.UTF16PtrFromString(`\\127.0.0.1\pipe\` + base)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(remote, jobWindowsPipeClientAccess, 0, nil, windows.OPEN_EXISTING, jobWindowsPipeOverlapped, 0)
	if err == nil {
		_ = windows.CloseHandle(handle)
		conn, acceptErr := endpoint.Accept()
		if acceptErr == nil {
			_ = conn.Close()
		}
		t.Fatal("UNC loopback client unexpectedly connected")
	}
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("UNC loopback error = %v, want ERROR_ACCESS_DENIED", err)
	}
	// UNC to loopback checks the local remote-client flag, not access from another host.
}

func newTestJobWindowsEndpoint(t *testing.T) *jobWindowsEndpoint {
	t.Helper()
	name := fmt.Sprintf(`\\.\pipe\pandorx-test-%d`, time.Now().UnixNano())
	endpoint, err := listenJobWindowsEndpoint(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = endpoint.Close() })
	return endpoint
}

func dialJobWindowsPipe(t *testing.T, name string) *os.File {
	t.Helper()
	pipeName, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(pipeName, jobWindowsPipeClientAccess, 0, nil, windows.OPEN_EXISTING, jobWindowsPipeOverlapped, 0)
	if err != nil {
		t.Fatalf("direct Win32 CreateFile %#x: %v", jobWindowsPipeClientAccess, err)
	}
	file := os.NewFile(uintptr(handle), name)
	if file == nil {
		_ = windows.CloseHandle(handle)
		t.Fatal("wrap direct Win32 client handle")
	}
	return file
}

func TestJobWindowsIPCEndpointSecurityMaskIsExact(t *testing.T) {
	if jobWindowsPipeClientAccess != windows.FILE_READ_DATA|windows.FILE_WRITE_DATA|windows.FILE_READ_ATTRIBUTES|windows.SYNCHRONIZE {
		t.Fatalf("client access = %#x, want only read/write data, read attributes, and synchronize", jobWindowsPipeClientAccess)
	}
	for _, forbidden := range []uint32{jobWindowsPipeCreateInstance, windows.FILE_APPEND_DATA, windows.GENERIC_WRITE} {
		if jobWindowsPipeClientAccess&forbidden != 0 {
			t.Fatalf("client access %#x includes forbidden right %#x", jobWindowsPipeClientAccess, forbidden)
		}
	}
}
