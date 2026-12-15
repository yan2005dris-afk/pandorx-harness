//go:build windows

package namedpipespike

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pipeAccessDuplex   = 0x00000003
	pipeFirstInstance  = 0x00080000
	pipeOverlapped     = 0x40000000
	pipeRejectRemote   = 0x00000008
	pipeCreateInstance = 0x00000004
	pipeClientAccess   = windows.FILE_READ_DATA | windows.FILE_WRITE_DATA | windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE
	pipeBufferSize     = 4096
	pipeInstanceLimit  = 1
)

var _ net.Conn = (*pipeConn)(nil)

type pipeSlot struct {
	name   string
	handle windows.Handle
}

type pipeConn struct {
	*os.File
	name string
}

type pipeAddr string

func (pipeAddr) Network() string         { return "windows-named-pipe" }
func (a pipeAddr) String() string        { return string(a) }
func (c *pipeConn) LocalAddr() net.Addr  { return pipeAddr(c.name) }
func (c *pipeConn) RemoteAddr() net.Addr { return pipeAddr("named-pipe-peer") }

func TestWindowsNamedPipeEightExclusiveSlotsAndSecurity(t *testing.T) {
	sid, err := currentPipeUserSID()
	if err != nil {
		t.Fatal(err)
	}
	names, err := uniquePipeNames()
	if err != nil {
		t.Fatal(err)
	}
	slots := make([]*pipeSlot, len(names))
	for i, name := range names {
		slots[i] = createTestPipe(t, name, sid)
		if err := verifyPipeSecurity(slots[i].handle, sid); err != nil {
			t.Fatalf("slot %02d security: %v", i, err)
		}
		var flags, outSize, inSize, maxInstances uint32
		if err := windows.GetNamedPipeInfo(slots[i].handle, &flags, &outSize, &inSize, &maxInstances); err != nil {
			t.Fatalf("inspect slot %02d: %v", i, err)
		}
		if maxInstances != pipeInstanceLimit {
			t.Fatalf("slot %02d max instances = %d, want %d", i, maxInstances, pipeInstanceLimit)
		}
		if collision, err := createPipe(name, sid, pipeFirstInstance, pipeInstanceLimit); err == nil {
			_ = windows.CloseHandle(collision)
			t.Fatalf("FILE_FLAG_FIRST_PIPE_INSTANCE accepted occupied slot %02d", i)
		}
	}
	if additional, err := createAdditionalPipeInstance(slots[0].name); err == nil {
		_ = windows.CloseHandle(additional)
		t.Fatal("DACL allowed a client to create another pipe instance")
	} else if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Fatalf("additional instance error = %v, want ERROR_ACCESS_DENIED from the client DACL", err)
	}
	if err := rejectRemotePipeClient(t, slots[7]); err != nil {
		t.Fatal(err)
	}
	slots[7] = createTestPipe(t, slots[7].name, sid)

	clients := make([]*pipeConn, len(slots))
	servers := make([]*pipeConn, len(slots))
	for i, slot := range slots {
		clients[i], servers[i] = connectPipeSlot(t, slot)
	}
	if extra, err := windows.CreateFile(mustUTF16(t, slots[0].name), pipeClientAccess, 0, nil, windows.OPEN_EXISTING, pipeOverlapped, 0); err == nil {
		_ = windows.CloseHandle(extra)
		t.Fatal("an occupied slot accepted a second concurrent client")
	} else if !errors.Is(err, windows.ERROR_PIPE_BUSY) {
		t.Fatalf("second client on occupied slot returned %v, want ERROR_PIPE_BUSY", err)
	}
	for i, client := range clients {
		payload := []byte{byte(i + 1)}
		if n, err := client.Write(payload); err != nil || n != 1 {
			t.Fatalf("slot %02d client write = %d, %v", i, n, err)
		}
		got := make([]byte, 1)
		if _, err := io.ReadFull(servers[i], got); err != nil || got[0] != payload[0] {
			t.Fatalf("slot %02d server read = %v, %v", i, got, err)
		}
		reply := []byte{payload[0] + 0x80}
		if n, err := servers[i].Write(reply); err != nil || n != 1 {
			t.Fatalf("slot %02d server write = %d, %v", i, n, err)
		}
		if _, err := io.ReadFull(client, got); err != nil || got[0] != reply[0] {
			t.Fatalf("slot %02d client read = %v, %v", i, got, err)
		}
	}
	for i := range clients {
		if err := clients[i].Close(); err != nil {
			t.Fatalf("close slot %02d client: %v", i, err)
		}
		if err := servers[i].Close(); err != nil {
			t.Fatalf("close slot %02d server: %v", i, err)
		}
	}

	// The old name must be reusable only after both instance handles close.
	slot := createTestPipe(t, slots[0].name, sid)
	client, server := connectPipeSlot(t, slot)
	if _, err := client.Write([]byte("again")); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 5)
	if _, err := io.ReadFull(server, got); err != nil || string(got) != "again" {
		t.Fatalf("recreated slot read = %q, %v", got, err)
	}
	_ = client.Close()
	_ = server.Close()
}

func TestWindowsNamedPipeFileNetConnDeadlinesAndClose(t *testing.T) {
	sid, err := currentPipeUserSID()
	if err != nil {
		t.Fatal(err)
	}
	names, err := uniquePipeNames()
	if err != nil {
		t.Fatal(err)
	}
	deadlineSlot := createTestPipe(t, names[0], sid)
	client, server := connectPipeSlot(t, deadlineSlot)
	if n, err := client.Write([]byte("ping")); err != nil || n != 4 {
		t.Fatalf("write = %d, %v", n, err)
	}
	got := make([]byte, 4)
	if _, err := io.ReadFull(server, got); err != nil || string(got) != "ping" {
		t.Fatalf("round-trip read = %q", got)
	}
	if err := server.SetReadDeadline(time.Now().Add(100 * time.Millisecond)); err != nil {
		t.Fatalf("os.File.SetReadDeadline on named pipe: %v", err)
	}
	if n, err := server.Read(make([]byte, 1)); n != 0 || !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("read deadline = %d, %v; want os.ErrDeadlineExceeded", n, err)
	}
	_ = client.Close()
	_ = server.Close()

	writeSlot := createTestPipe(t, names[1], sid)
	writeClient, writeServer := connectPipeSlot(t, writeSlot)
	if err := writeClient.SetWriteDeadline(time.Now().Add(150 * time.Millisecond)); err != nil {
		t.Fatalf("os.File.SetWriteDeadline on named pipe: %v", err)
	}
	data := make([]byte, 8<<20)
	timedOut := false
	for written := 0; written < len(data); {
		n, err := writeClient.Write(data[written:])
		written += n
		if errors.Is(err, os.ErrDeadlineExceeded) {
			timedOut = true
			break
		}
		if err != nil || n == 0 {
			t.Fatalf("write before deadline = %d bytes, %v", written, err)
		}
	}
	if !timedOut {
		t.Fatal("write deadline did not interrupt a blocked named-pipe write")
	}
	_ = writeClient.Close()
	_ = writeServer.Close()

	closeSlot := createTestPipe(t, names[2], sid)
	closeClient, closeServer := connectPipeSlot(t, closeSlot)
	readDone := make(chan error, 1)
	go func() { _, err := closeServer.Read(make([]byte, 1)); readDone <- err }()
	time.Sleep(50 * time.Millisecond)
	select {
	case err := <-readDone:
		t.Fatalf("Read finished before Close could unblock it: %v", err)
	default:
	}
	closeDone := make(chan error, 1)
	go func() { closeDone <- closeServer.Close() }()
	select {
	case err := <-readDone:
		if err == nil {
			t.Fatal("Read unexpectedly succeeded while Close ran concurrently")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("os.File.Close did not unblock a pending named-pipe Read")
	}
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("concurrent Close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("concurrent Close did not finish")
	}
	_ = closeClient.Close()
}

func currentPipeUserSID() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("get current account SID: %w", err)
	}
	if user == nil || user.User.Sid == nil {
		return nil, fmt.Errorf("current account SID is unavailable")
	}
	return user.User.Sid, nil
}

func uniquePipeNames() ([]string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	names := make([]string, 8)
	for i := range names {
		names[i] = fmt.Sprintf(`\\.\pipe\pandorx-a28-spike-%x-slot-%02d`, nonce[:], i)
	}
	return names, nil
}

func createTestPipe(t *testing.T, name string, sid *windows.SID) *pipeSlot {
	t.Helper()
	handle, err := createPipe(name, sid, pipeFirstInstance, pipeInstanceLimit)
	if err != nil {
		t.Fatalf("create exclusive pipe %q: %v", name, err)
	}
	slot := &pipeSlot{name: name, handle: handle}
	t.Cleanup(func() {
		if slot.handle != windows.InvalidHandle {
			_ = windows.CancelIoEx(slot.handle, nil)
			_ = windows.CloseHandle(slot.handle)
		}
	})
	return slot
}

func mustUTF16(t *testing.T, value string) *uint16 {
	t.Helper()
	result, err := windows.UTF16PtrFromString(value)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func createPipe(name string, sid *windows.SID, flags, maxInstances uint32) (windows.Handle, error) {
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("O:%sD:P(A;;0x%08X;;;%s)", sid.String(), pipeClientAccess, sid.String()))
	if err != nil {
		return windows.InvalidHandle, err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	pipeName, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateNamedPipe(pipeName, pipeAccessDuplex|pipeOverlapped|flags, pipeRejectRemote, maxInstances, pipeBufferSize, pipeBufferSize, 0, sa)
}

func createAdditionalPipeInstance(name string) (windows.Handle, error) {
	pipeName, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return windows.CreateNamedPipe(pipeName, pipeAccessDuplex|pipeOverlapped, pipeRejectRemote, pipeInstanceLimit, pipeBufferSize, pipeBufferSize, 0, nil)
}

func verifyPipeSecurity(handle windows.Handle, expected *windows.SID) error {
	sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, ownerDefaulted, err := sd.Owner()
	if err != nil || ownerDefaulted || owner == nil || !owner.Equals(expected) {
		return fmt.Errorf("pipe owner differs from current account: %v", err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		return fmt.Errorf("pipe DACL is not protected: %v", err)
	}
	dacl, defaulted, err := sd.DACL()
	if err != nil || defaulted || dacl == nil || dacl.AceCount != 1 {
		return fmt.Errorf("pipe DACL missing/defaulted/unexpected: %v", err)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		return err
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags != 0 || ace.Mask != pipeClientAccess || ace.Mask&pipeCreateInstance != 0 {
		return fmt.Errorf("unexpected client DACL rights %#x", ace.Mask)
	}
	if !(*windows.SID)(unsafe.Pointer(&ace.SidStart)).Equals(expected) {
		return fmt.Errorf("pipe DACL grants a different SID")
	}
	return nil
}

func rejectRemotePipeClient(t *testing.T, slot *pipeSlot) error {
	t.Helper()
	accepted := startPipeAccept(slot.handle)
	base := strings.TrimPrefix(slot.name, `\\.\pipe\`)
	remote, err := windows.UTF16PtrFromString(fmt.Sprintf(`\\127.0.0.1\pipe\%s`, base))
	if err != nil {
		return err
	}
	remoteHandle, remoteErr := windows.CreateFile(remote, pipeClientAccess, 0, nil, windows.OPEN_EXISTING, pipeOverlapped, 0)
	if remoteErr == nil {
		remoteConn := wrapPipeConn(remoteHandle, slot.name)
		if err := <-accepted; err != nil {
			_ = remoteConn.Close()
			return fmt.Errorf("accept unexpected remote connection: %w", err)
		}
		serverHandle := slot.handle
		slot.handle = windows.InvalidHandle
		serverConn := wrapPipeConn(serverHandle, slot.name)
		_ = remoteConn.Close()
		_ = serverConn.Close()
		return fmt.Errorf("remote UNC client unexpectedly connected to %q", base)
	}
	clientConn, serverConn, err := completeLocalConnection(t, slot, accepted)
	if err != nil {
		return err
	}
	_ = clientConn.Close()
	_ = serverConn.Close()
	if !errors.Is(remoteErr, windows.ERROR_ACCESS_DENIED) {
		return fmt.Errorf("remote UNC returned %v, not ERROR_ACCESS_DENIED; rejection is unverified", remoteErr)
	}
	return nil
}

func connectPipeSlot(t *testing.T, slot *pipeSlot) (*pipeConn, *pipeConn) {
	t.Helper()
	client, server, err := completeLocalConnection(t, slot, startPipeAccept(slot.handle))
	if err != nil {
		t.Fatal(err)
	}
	return client, server
}

func startPipeAccept(handle windows.Handle) chan error {
	accepted := make(chan error, 1)
	go func() { accepted <- acceptPipe(handle) }()
	return accepted
}

func completeLocalConnection(t *testing.T, slot *pipeSlot, accepted <-chan error) (*pipeConn, *pipeConn, error) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(slot.name)
	if err != nil {
		return nil, nil, err
	}
	handle, err := windows.CreateFile(name, pipeClientAccess, 0, nil, windows.OPEN_EXISTING, pipeOverlapped, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("CreateFile with explicit access %#x: %w", pipeClientAccess, err)
	}
	client := wrapPipeConn(handle, slot.name)
	select {
	case err := <-accepted:
		if err != nil {
			_ = client.Close()
			return nil, nil, fmt.Errorf("ConnectNamedPipe: %w", err)
		}
		serverHandle := slot.handle
		slot.handle = windows.InvalidHandle
		server := wrapPipeConn(serverHandle, slot.name)
		t.Cleanup(func() {
			_ = client.Close()
			_ = server.Close()
		})
		return client, server, nil
	case <-time.After(6 * time.Second):
		_ = client.Close()
		return nil, nil, fmt.Errorf("timed out waiting for ConnectNamedPipe")
	}
}

func wrapPipeConn(handle windows.Handle, name string) *pipeConn {
	return &pipeConn{File: os.NewFile(uintptr(handle), name), name: name}
}

func acceptPipe(handle windows.Handle) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	overlapped := windows.Overlapped{HEvent: event}
	err = windows.ConnectNamedPipe(handle, &overlapped)
	if err == nil || errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}
	result, err := windows.WaitForSingleObject(event, 5000)
	if err != nil || result != 0 {
		_ = windows.CancelIoEx(handle, &overlapped)
		_, _ = windows.WaitForSingleObject(event, 0xFFFFFFFF)
		if err != nil {
			return err
		}
		return fmt.Errorf("ConnectNamedPipe wait result %#x", result)
	}
	var transferred uint32
	return windows.GetOverlappedResult(handle, &overlapped, &transferred, false)
}
