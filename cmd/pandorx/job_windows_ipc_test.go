//go:build windows

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/ipc"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"golang.org/x/sys/windows"
)

func TestJobWindowsIPCEndpointEightExclusiveSlotsAndSecurity(t *testing.T) {
	endpoint := newTestJobWindowsEndpoint(t)
	defer endpoint.Close()
	if len(endpoint.slots) != 8 {
		t.Fatalf("slot count = %d, want 8", len(endpoint.slots))
	}
	sid, err := ipc.CursorUserSID()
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

func TestJobWindowsIPCClientReconnectsFromDurableCursorAndRedelivers(t *testing.T) {
	workspace := t.TempDir()
	dbPath := filepath.Join(workspace, "jobs.db")
	seedInterleavedWindowsJobs(t, dbPath, "windows-job", "other-windows-job")
	endpointName := fmt.Sprintf(`\\.\pipe\pandorx-client-%d`, time.Now().UnixNano())
	stop := startJobWindowsBrokerForTest(t, endpointName, workspace, dbPath, defaultJobWindowsBrokerLimits)
	defer func() { stop() }()

	failure := errors.New("synthetic consumer failure")
	failed := newTestJobWindowsClient(t, endpointName, workspace, dbPath, "windows-job")
	var firstCursor int64
	failed.Consume = func(_ context.Context, event project.DelegateJobEvent) error {
		firstCursor = event.Cursor
		return failure
	}
	if err := failed.Run(context.Background()); !errors.Is(err, failure) {
		t.Fatalf("client error = %v; want consumer failure", err)
	}
	if cursor, err := failed.store.Load(); err != nil || cursor != 0 {
		t.Fatalf("cursor after failed delivery = %d, %v; want 0", cursor, err)
	}

	stop()
	stop = startJobWindowsBrokerForTest(t, endpointName, workspace, dbPath, defaultJobWindowsBrokerLimits)
	redelivered := runJobWindowsClientOnce(t, newTestJobWindowsClient(t, endpointName, workspace, dbPath, "windows-job"))
	if redelivered != firstCursor {
		t.Fatalf("redelivered cursor = %d, want %d", redelivered, firstCursor)
	}

	stop()
	stop = startJobWindowsBrokerForTest(t, endpointName, workspace, dbPath, defaultJobWindowsBrokerLimits)
	resumedClient := newTestJobWindowsClient(t, endpointName, workspace, dbPath, "windows-job")
	resumed := runJobWindowsClientOnce(t, resumedClient)
	if resumed <= redelivered || resumed == redelivered+1 {
		t.Fatalf("resumed cursor = %d; want an ordered global cursor gap after %d", resumed, redelivered)
	}
	if cursor, err := resumedClient.store.Load(); err != nil || cursor != resumed {
		t.Fatalf("durable cursor after accepted event = %d, %v; want %d", cursor, err, resumed)
	}

	stop()
	stop = startJobWindowsBrokerForTest(t, endpointName, workspace, dbPath, defaultJobWindowsBrokerLimits)
	failedAgain := newTestJobWindowsClient(t, endpointName, workspace, dbPath, "windows-job")
	var secondCursor int64
	failedAgain.Consume = func(_ context.Context, event project.DelegateJobEvent) error {
		secondCursor = event.Cursor
		return failure
	}
	if err := failedAgain.Run(context.Background()); !errors.Is(err, failure) {
		t.Fatalf("second client error = %v; want consumer failure", err)
	}
	if cursor, err := failedAgain.store.Load(); err != nil || cursor != resumed {
		t.Fatalf("cursor after second failed delivery = %d, %v; want %d", cursor, err, resumed)
	}

	stop()
	stop = startJobWindowsBrokerForTest(t, endpointName, workspace, dbPath, defaultJobWindowsBrokerLimits)
	redeliveredAgain := runJobWindowsClientOnce(t, newTestJobWindowsClient(t, endpointName, workspace, dbPath, "windows-job"))
	if redeliveredAgain != secondCursor {
		t.Fatalf("second redelivered cursor = %d, want %d", redeliveredAgain, secondCursor)
	}
	if job := getJob(t, dbPath, "windows-job"); job.State != "needs_input" {
		t.Fatalf("job after reconnect, redelivery, and cancellation = %q, want needs_input", job.State)
	}
}

func TestJobWindowsIPCBrokerBoundsSlowClientsAndFrames(t *testing.T) {
	workspace := t.TempDir()
	dbPath := filepath.Join(workspace, "jobs.db")
	seedNeedsInputJob(t, dbPath, "windows-broker-fixture", "Synthetic test question")
	endpointName := fmt.Sprintf(`\\.\pipe\pandorx-limits-%d`, time.Now().UnixNano())
	limits := jobWindowsBrokerLimits{maxConnections: 2, readTimeout: 250 * time.Millisecond, writeTimeout: time.Second}
	stop := startJobWindowsBrokerForTest(t, endpointName, workspace, dbPath, limits)
	defer func() { stop() }()

	slow, err := dialJobWindowsClientPipe(context.Background(), endpointName)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	if _, err := io.WriteString(slow, `{"jsonrpc":"2.0"`); err != nil {
		t.Fatal(err)
	}
	fast, err := dialJobWindowsClientPipe(context.Background(), endpointName)
	if err != nil {
		t.Fatal(err)
	}
	writeJobWindowsRequest(t, fast, "fast", "jobs/subscribe", map[string]any{
		"protocol": ipc.Protocol, "version": 1, "type": "subscribe", "request_id": "fast", "job_id": "windows-broker-fixture", "after_cursor": 100,
	})
	accepted := readJobWindowsResponse(t, fast)
	if result, ok := accepted["result"].(map[string]any); !ok || result["type"] != "accepted" {
		t.Fatalf("fast client response = %#v", accepted)
	}
	writeJobWindowsRequest(t, fast, "checkpoint", "jobs/checkpoint", map[string]any{
		"protocol": ipc.Protocol, "version": 1, "type": "checkpoint", "request_id": "checkpoint", "job_id": "windows-broker-fixture",
	})
	checkpoint := readJobWindowsResponse(t, fast)
	if result, ok := checkpoint["result"].(map[string]any); !ok || result["type"] != "checkpoint" || result["state"] != "needs_input" || result["question"] != "Synthetic test question" {
		t.Fatalf("A25 checkpoint response = %#v", checkpoint)
	}
	writeJobWindowsRequest(t, fast, "invalid-answer", "jobs/answer", map[string]any{
		"protocol": ipc.Protocol, "version": 1, "type": "answer", "request_id": "invalid-answer", "job_id": "windows-broker-fixture", "answer": "",
	})
	invalidAnswer := readJobWindowsResponse(t, fast)
	if failure, ok := invalidAnswer["error"].(map[string]any); !ok || failure["code"] != float64(-32602) || failure["message"] != "invalid answer" {
		t.Fatalf("A25 invalid answer response = %#v", invalidAnswer)
	}

	overLimit, err := dialJobWindowsClientPipe(context.Background(), endpointName)
	if err != nil {
		t.Fatal(err)
	}
	defer overLimit.Close()
	if err := overLimit.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if n, err := overLimit.Read(make([]byte, 1)); n != 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("connection over configured limit read = %d, %v; want closed", n, err)
	}
	_ = fast.Close()

	if err := slow.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	parseError := readJobWindowsResponse(t, slow)
	if failure, ok := parseError["error"].(map[string]any); !ok || failure["code"] != float64(-32700) {
		t.Fatalf("slow client timeout response = %#v", parseError)
	}
	_ = slow.Close()
	_ = overLimit.Close()
	stop()
	endpointName = fmt.Sprintf(`\\.\pipe\pandorx-frame-%d`, time.Now().UnixNano())
	stop = startJobWindowsBrokerForTest(t, endpointName, workspace, dbPath, defaultJobWindowsBrokerLimits)

	framed, err := dialJobWindowsClientPipe(context.Background(), endpointName)
	if err != nil {
		t.Fatal(err)
	}
	defer framed.Close()
	oversized := append([]byte(strings.Repeat("x", jobStdioMaxFrame+1)), '\n')
	for len(oversized) > 0 {
		written, err := framed.Write(oversized)
		if err != nil {
			t.Fatal(err)
		}
		if written == 0 {
			t.Fatal("oversized frame write made no progress")
		}
		oversized = oversized[written:]
	}
	_ = framed.SetReadDeadline(time.Now().Add(time.Second))
	oversizedResponse := readJobWindowsResponse(t, framed)
	if failure, ok := oversizedResponse["error"].(map[string]any); !ok || failure["code"] != float64(-32700) {
		t.Fatalf("oversized frame response = %#v", oversizedResponse)
	}
	if job := getJob(t, dbPath, "windows-broker-fixture"); job.State != "needs_input" {
		t.Fatalf("job after invalid answer and connection cleanup = %q, want needs_input", job.State)
	}
}

func newTestJobWindowsClient(t *testing.T, endpoint, workspace, dbPath, jobID string) *jobWindowsClient {
	t.Helper()
	client, err := newJobWindowsClient(endpoint, workspace, dbPath, jobID, nil)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func runJobWindowsClientOnce(t *testing.T, client *jobWindowsClient) int64 {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var cursor int64
	client.Consume = func(_ context.Context, event project.DelegateJobEvent) error {
		cursor = event.Cursor
		cancel()
		return nil
	}
	if err := client.Run(ctx); err != nil {
		t.Fatal(err)
	}
	return cursor
}

func seedInterleavedWindowsJobs(t *testing.T, dbPath, jobID, otherID string) {
	t.Helper()
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	for _, id := range []string{jobID, otherID} {
		if err := repo.Enqueue(ctx, &project.DelegateJob{ID: id, Role: "implementer", Task: "synthetic", State: "queued"}); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	claimed, err := repo.Claim(ctx, "windows-client-test-worker", time.Minute)
	if err != nil || claimed == nil || claimed.ID != jobID {
		_ = db.Close()
		t.Fatalf("claim target synthetic job = %+v, %v", claimed, err)
	}
	other, err := repo.Claim(ctx, "windows-client-test-worker", time.Minute)
	if err != nil || other == nil || other.ID != otherID {
		_ = db.Close()
		t.Fatalf("claim other synthetic job = %+v, %v", other, err)
	}
	for _, job := range []*project.DelegateJob{claimed, other} {
		if err := repo.PauseNeedsInput(ctx, leaseOf(job), "Synthetic question", "synthetic-lineage", "synthetic-step"); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func startJobWindowsBrokerForTest(t *testing.T, endpointName, workspace, dbPath string, limits jobWindowsBrokerLimits) func() {
	t.Helper()
	endpoint, err := listenJobWindowsEndpoint(endpointName)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveJobSubscriptionBroker(ctx, &jobWindowsListener{jobWindowsEndpoint: endpoint}, workspace, dbPath, limits, io.Discard)
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Windows broker exited: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Error("Windows broker did not stop after cancellation")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

func writeJobWindowsRequest(t *testing.T, conn net.Conn, id, method string, params any) {
	t.Helper()
	data := append(mustJSON(t, map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}), '\n')
	for len(data) > 0 {
		written, err := conn.Write(data)
		if err != nil {
			t.Fatal(err)
		}
		if written == 0 {
			t.Fatal("request write made no progress")
		}
		data = data[written:]
	}
}

func readJobWindowsResponse(t *testing.T, conn net.Conn) map[string]any {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), jobStdioMaxFrame+1)
	if !scanner.Scan() {
		t.Fatalf("read Windows broker response: %v", scanner.Err())
	}
	var message map[string]any
	if err := json.Unmarshal(scanner.Bytes(), &message); err != nil {
		t.Fatalf("decode Windows broker response %q: %v", scanner.Text(), err)
	}
	return message
}
