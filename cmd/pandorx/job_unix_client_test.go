//go:build linux || darwin

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestJobStdioUnixClientDeliversOrderedFilteredEventsAndResumes(t *testing.T) {
	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	seedInterleavedJobs(t, dbPath, "client-job", "other-job")
	socket := startJobUnixBrokerForTest(t, workspace, dbPath, defaultJobUnixBrokerLimits)
	client := newTestJobUnixClient(t, socket, workspace, dbPath, "client-job")
	ctx, cancel := context.WithCancel(context.Background())
	entered, release := make(chan struct{}), make(chan struct{})
	first := make(chan int64, 1)
	client.consume = func(ctx context.Context, event project.DelegateJobEvent) error {
		first <- event.Cursor
		close(entered)
		select {
		case <-release:
			cancel()
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("client did not deliver the first event")
	}
	if cursor, err := client.store.load(); err != nil || cursor != 0 {
		t.Fatalf("cursor during slow delivery = %d, %v; want 0", cursor, err)
	}
	firstCursor := <-first
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if cursor, err := client.store.load(); err != nil || cursor != firstCursor {
		t.Fatalf("confirmed cursor = %d, %v; want %d", cursor, err, firstCursor)
	}

	resumed := newTestJobUnixClient(t, socket, workspace, dbPath, "client-job")
	resumeCtx, stop := context.WithCancel(context.Background())
	var got []int64
	resumed.consume = func(_ context.Context, event project.DelegateJobEvent) error {
		got = append(got, event.Cursor)
		if len(got) == 2 {
			stop()
		}
		return nil
	}
	if err := resumed.Run(resumeCtx); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] <= firstCursor || got[0] == firstCursor+1 || got[1] <= got[0] {
		t.Fatalf("resumed filtered cursors = %v; want ordered events after %d with a valid gap", got, firstCursor)
	}
	if job := getJob(t, dbPath, "client-job"); job.State != "needs_input" {
		t.Fatalf("job after client cancellation = %q, want needs_input", job.State)
	}
}

func TestJobStdioUnixClientRedeliversEventAfterDeliveryFailure(t *testing.T) {
	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	seedNeedsInputJob(t, dbPath, "redelivery-job", "Synthetic question")
	socket := startJobUnixBrokerForTest(t, workspace, dbPath, defaultJobUnixBrokerLimits)
	client := newTestJobUnixClient(t, socket, workspace, dbPath, "redelivery-job")
	failure := errors.New("synthetic consumer failure after observing event")
	var delivered int64
	client.consume = func(_ context.Context, event project.DelegateJobEvent) error {
		delivered = event.Cursor
		return failure
	}
	if err := client.Run(context.Background()); !errors.Is(err, failure) {
		t.Fatalf("client error = %v; want callback failure", err)
	}
	if cursor, err := client.store.load(); err != nil || cursor != 0 {
		t.Fatalf("cursor after failed delivery = %d, %v; want 0", cursor, err)
	}

	restarted := newTestJobUnixClient(t, socket, workspace, dbPath, "redelivery-job")
	ctx, cancel := context.WithCancel(context.Background())
	var redelivered int64
	restarted.consume = func(_ context.Context, event project.DelegateJobEvent) error {
		redelivered = event.Cursor
		cancel()
		return nil
	}
	if err := restarted.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if redelivered != delivered {
		t.Fatalf("redelivered cursor = %d, want %d", redelivered, delivered)
	}
}

func TestJobStdioUnixClientReconnectsFromConfirmedCursor(t *testing.T) {
	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	seedQueuedJob(t, dbPath, "reconnect-job")
	socket := tempJobUnixSocketPath(t)
	startBroker := func() func() {
		return startJobUnixBrokerAtPathForTest(t, socket, workspace, dbPath)
	}
	stopBroker := startBroker()
	client := newTestJobUnixClient(t, socket, workspace, dbPath, "reconnect-job")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var delivered []int64
	client.consume = func(_ context.Context, event project.DelegateJobEvent) error {
		delivered = append(delivered, event.Cursor)
		if len(delivered) == 1 {
			stopBroker()
			addJobEventsAfterReconnect(t, dbPath, "reconnect-job")
			stopBroker = startBroker()
			return nil
		}
		if event.Cursor <= delivered[0] {
			return errors.New("reconnected client redelivered a confirmed event")
		}
		cancel()
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("client did not reconnect and deliver a later event")
	}
	if len(delivered) != 2 || delivered[1] <= delivered[0] {
		t.Fatalf("reconnected deliveries = %v; want two increasing cursors", delivered)
	}
	if cursor, err := client.store.load(); err != nil || cursor != delivered[1] {
		t.Fatalf("cursor after reconnect = %d, %v; want %d", cursor, err, delivered[1])
	}
}

func TestJobStdioUnixClientRejectsTrailingJSON(t *testing.T) {
	var message map[string]any
	if err := decodeJobUnixJSON([]byte(`{"first":1} {"second":2}`), &message); err == nil {
		t.Fatal("multiple JSON values in one NDJSON frame were accepted")
	}
}

func TestJobSubscriptionClientUsesInjectedStreamAndPersistsAcceptedCursor(t *testing.T) {
	workspace, dbPath := t.TempDir(), filepath.Join(t.TempDir(), "jobs.db")
	store, err := newJobCursorStore(workspace, dbPath, "shared-client-job", jobSubscriptionClientProtocol+"/1", "job_id")
	if err != nil {
		t.Fatal(err)
	}
	clientConn, serverConn := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan project.DelegateJobEvent, 1)
	client := &jobSubscriptionClient{
		dial:  func(context.Context) (net.Conn, error) { return clientConn, nil },
		jobID: "shared-client-job",
		store: store,
		consume: func(_ context.Context, event project.DelegateJobEvent) error {
			events <- event
			cancel()
			return nil
		},
	}
	serverErr := make(chan error, 1)
	go func() {
		defer serverConn.Close()
		scanner := bufio.NewScanner(serverConn)
		if !scanner.Scan() {
			serverErr <- errors.New("client did not send a subscription request")
			return
		}
		var request jobRPCRequest
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			serverErr <- err
			return
		}
		var params jobProtocolParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			serverErr <- err
			return
		}
		accepted := jobSubscriptionAccepted{
			Protocol: jobSubscriptionClientProtocol, Version: 1, Type: "accepted",
			RequestID: params.RequestID, SubscriptionID: "shared-subscription",
			JobID: params.JobID, AfterCursor: 0,
		}
		encoder := json.NewEncoder(serverConn)
		if err := encoder.Encode(jobRPCResponse{JSONRPC: "2.0", ID: request.ID, Result: accepted}); err != nil {
			serverErr <- err
			return
		}
		envelope := jobSubscriptionEventEnvelope{
			Protocol: jobSubscriptionClientProtocol, Version: 1, Type: "job_event",
			SubscriptionID: accepted.SubscriptionID,
			Event:          project.DelegateJobEvent{JobID: params.JobID, Cursor: 42},
		}
		if err := encoder.Encode(jobRPCNotification{JSONRPC: "2.0", Method: "jobs/event", Params: envelope}); err != nil {
			serverErr <- err
			return
		}
		serverErr <- nil
	}()
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx) }()
	select {
	case event := <-events:
		if event.JobID != "shared-client-job" || event.Cursor != 42 {
			t.Fatalf("shared client event = %+v, want job cursor 42", event)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shared client did not consume the event over the injected stream")
	}
	if err := <-serverErr; err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if cursor, err := store.load(); err != nil || cursor != 42 {
		t.Fatalf("persisted shared cursor = %d, %v; want 42", cursor, err)
	}
}

func newTestJobUnixClient(t *testing.T, socket, workspace, dbPath, jobID string) *jobUnixClient {
	t.Helper()
	client, err := newJobUnixClient(socket, workspace, dbPath, jobID, nil)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func seedInterleavedJobs(t *testing.T, dbPath, jobID, otherID string) {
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
	claimed, err := repo.Claim(ctx, "client-test-worker", time.Minute)
	if err != nil || claimed == nil || claimed.ID != jobID {
		_ = db.Close()
		t.Fatalf("claim synthetic job = %+v, %v", claimed, err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), "Synthetic question", "synthetic-lineage", "synthetic-step"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func seedQueuedJob(t *testing.T, dbPath, jobID string) {
	t.Helper()
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	if err := repo.Enqueue(context.Background(), &project.DelegateJob{ID: jobID, Role: "implementer", Task: "synthetic", State: "queued"}); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func addJobEventsAfterReconnect(t *testing.T, dbPath, jobID string) {
	t.Helper()
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	claimed, err := repo.Claim(ctx, "reconnect-test-worker", time.Minute)
	if err != nil || claimed == nil || claimed.ID != jobID {
		_ = db.Close()
		t.Fatalf("claim reconnect job = %+v, %v", claimed, err)
	}
	if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), "Synthetic question", "synthetic-lineage", "synthetic-step"); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func startJobUnixBrokerAtPathForTest(t *testing.T, socketPath, workspace, dbPath string) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- serveJobUnixBrokerWithLimits(ctx, socketPath, workspace, dbPath, defaultJobUnixBrokerLimits)
	}()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("unix broker exited: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Error("unix broker did not stop after cancellation")
			}
		})
	}
	t.Cleanup(stop)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		info, err := os.Lstat(socketPath)
		if err == nil && info.Mode()&os.ModeSocket != 0 && info.Mode().Perm() == 0o600 {
			return stop
		}
		time.Sleep(10 * time.Millisecond)
	}
	stop()
	t.Fatal("unix broker did not create its socket")
	return stop
}
