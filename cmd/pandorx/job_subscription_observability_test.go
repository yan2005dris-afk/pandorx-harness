package main

import (
	"bufio"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/project/adapters/ipc"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"modernc.org/sqlite"
)

const subscriptionLatencySamples = 50

type subscriptionQueryCounts struct {
	queryCalls atomic.Int64
	pings      atomic.Int64
}

type subscriptionCountingConnector struct {
	driver.Connector
	counts *subscriptionQueryCounts
}

func (c subscriptionCountingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return subscriptionCountingConn{Conn: conn, counts: c.counts}, nil
}

type subscriptionCountingConn struct {
	driver.Conn
	counts *subscriptionQueryCounts
}

func (c subscriptionCountingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.counts.queryCalls.Add(1)
	queryer, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return queryer.QueryContext(ctx, query, args)
}

func (c subscriptionCountingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.counts.queryCalls.Add(1)
	execer, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return execer.ExecContext(ctx, query, args)
}

func (c subscriptionCountingConn) Ping(ctx context.Context) error {
	c.counts.pings.Add(1)
	pinger, ok := c.Conn.(driver.Pinger)
	if !ok {
		return driver.ErrSkip
	}
	return pinger.Ping(ctx)
}

// TestJobSubscriptionPollQueryCount mirrors OpenReadOnly's read-only startup
// checks and then runs the production event repository query through a
// test-local SQLite connector. This avoids registering a process-global driver
// or adding production instrumentation.
func TestJobSubscriptionPollQueryCount(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	seedNeedsInputJob(t, dbPath, "query-count-job", "synthetic question")
	counts := &subscriptionQueryCounts{}
	if _, err := instrumentedReadOnlyEventPoll(t.Context(), dbPath, "query-count-job", counts); err != nil {
		t.Fatal(err)
	}
	if got := counts.queryCalls.Load(); got != 4 {
		t.Fatalf("read-only poll intercepted query calls = %d, want 4 (two table checks, schema version, event query)", got)
	}
	if got := counts.pings.Load(); got != 1 {
		t.Fatalf("read-only poll connection pings = %d, want 1", got)
	}
	t.Logf("one poll: intercepted_query_calls=%d sqlite_pings=%d; modernc Ping issues one additional `select 1`, so physical_sql_statements=5; source opens/closes a reader for every poll", counts.queryCalls.Load(), counts.pings.Load())
}

func instrumentedReadOnlyEventPoll(ctx context.Context, dbPath, jobID string, counts *subscriptionQueryCounts) ([]project.DelegateJobEvent, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(dbPath)}
	query := url.Values{}
	query.Set("mode", "ro")
	query.Add("_pragma", "busy_timeout(5000)")
	query.Add("_pragma", "query_only(ON)")
	uri.RawQuery = query.Encode()
	base, err := sqlite.NewConnector(uri.String())
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(subscriptionCountingConnector{Connector: base, counts: counts})
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return nil, err
	}
	var workspaceSchema int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?;`, "project_decisions").Scan(&workspaceSchema); err != nil {
		return nil, err
	}
	if workspaceSchema > 0 {
		var migrations int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?;`, "schema_migrations").Scan(&migrations); err != nil {
			return nil, err
		}
		if migrations > 0 {
			var version int
			if err := db.QueryRowContext(ctx, `SELECT version FROM schema_migrations WHERE scope = ?`, string(platsqlite.ScopeWorkspace)).Scan(&version); err != nil && err != sql.ErrNoRows {
				return nil, err
			}
		}
	}
	return projectsqlite.NewDelegateJobRepositorySQLite(db).ListJobEvents(ctx, jobID, 0, jobStdioEventPollLimit)
}

// TestJobSubscriptionObservabilityReport produces host-specific descriptive
// values; it deliberately asserts behavior, not timing or memory thresholds.
func TestJobSubscriptionObservabilityReport(t *testing.T) {
	workspace := t.TempDir()
	dbPath := workerDBPath(workspace)
	db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	ctx, cancel := context.WithCancel(context.Background())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serverDone := make(chan error, 1)
	go func() {
		serverDone <- serveJobSubscriptionBroker(ctx, listener, workspace, dbPath, defaultJobSubscriptionBrokerLimits, nil)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-serverDone:
		case <-time.After(2 * time.Second):
			t.Error("job subscription broker did not stop")
		}
	})

	latencies := make([]time.Duration, 0, subscriptionLatencySamples)
	jobID := "latency-repeated"
	seedNeedsInputJob(t, dbPath, jobID, "synthetic latency question")
	events, err := repo.ListJobEvents(t.Context(), jobID, 0, jobStdioEventPollLimit)
	if err != nil || len(events) == 0 {
		t.Fatalf("seed events for %s: count=%d err=%v", jobID, len(events), err)
	}
	conn, scanner := subscribeForObservation(t, listener.Addr().String(), jobID, events[len(events)-1].Cursor)
	defer conn.Close()
	for i := range subscriptionLatencySamples {
		// Stratified phase offsets avoid measuring only the immediate post-delivery
		// boundary of the 100 ms ticker. The offsets cover the poll interval without
		// relying on wall-clock performance thresholds.
		time.Sleep(time.Duration((i*37+17)%100) * time.Millisecond)
		if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		if err := repo.ResumeWithAnswer(t.Context(), jobID, "synthetic answer"); err != nil {
			t.Fatalf("commit synthetic transition: %v", err)
		}
		committedAt := time.Now()
		event := readObservedJobEvent(t, scanner, jobID)
		if event.State != string(project.DelegateJobQueued) || event.FromState != string(project.DelegateJobNeedsInput) {
			t.Fatalf("received event = %s -> %s, want needs_input -> queued", event.FromState, event.State)
		}
		latencies = append(latencies, time.Since(committedAt))
		if i+1 < subscriptionLatencySamples {
			claimed, err := repo.Claim(t.Context(), "observability-drain", time.Minute)
			if err != nil || claimed == nil || claimed.ID != jobID {
				t.Fatalf("claim measured job %s for next sample: claimed=%+v err=%v", jobID, claimed, err)
			}
			if err := repo.PauseNeedsInput(t.Context(), leaseOf(claimed), "synthetic latency question", "observability-lineage", "observability-step"); err != nil {
				t.Fatalf("prepare next synthetic transition: %v", err)
			}
		}
	}
	if claimed, err := repo.Claim(t.Context(), "observability-drain", time.Minute); err != nil || claimed == nil || claimed.ID != jobID {
		t.Fatalf("drain final measured job before heap samples: claimed=%+v err=%v", claimed, err)
	}
	_ = conn.Close()

	sorted := append([]time.Duration(nil), latencies...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var version string
	if err := db.QueryRowContext(t.Context(), `SELECT sqlite_version()`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	t.Logf("latency samples=%d commit_to_event p50=%s p95=%s p99=%s; Go=%s SQLite=%s OS=%s/%s poll_interval=%s",
		len(sorted), percentileDuration(sorted, .50), percentileDuration(sorted, .95), percentileDuration(sorted, .99), runtime.Version(), version, runtime.GOOS, runtime.GOARCH, jobStdioPollInterval)
	t.Logf("logical polling: one ListJobEvents call per active subscriber per ticker event, established by cmd/pandorx/job_stdio.go; ticker events themselves are not exposed as runtime telemetry")
	for _, count := range measureSubscriptionHeap(t, dbPath, listener.Addr().String(), repo) {
		t.Logf("subscribers=%d median_retained_heap_delta=%d bytes across 3 samples after 2 poll ticks and GC", count.subscribers, count.delta)
	}
}

func subscribeForObservation(t *testing.T, address, jobID string, cursor int64) (net.Conn, *bufio.Scanner) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	params, _ := json.Marshal(jobProtocolParams{Protocol: "pandorx.job-subscription", Version: 1, Type: "subscribe", RequestID: "observability", JobID: jobID, AfterCursor: json.RawMessage(fmt.Sprint(cursor))})
	request, _ := json.Marshal(jobRPCRequest{JSONRPC: "2.0", ID: json.RawMessage(`"observability"`), Method: "jobs/subscribe", Params: params})
	if err := ipc.WriteFrame(conn, request); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), jobStdioMaxFrame+1)
	if !scanner.Scan() {
		_ = conn.Close()
		t.Fatalf("read subscribe acceptance: %v", scanner.Err())
	}
	var response jobRPCResponse
	if err := json.Unmarshal(scanner.Bytes(), &response); err != nil || response.Error != nil {
		_ = conn.Close()
		t.Fatalf("subscribe acceptance = %s, err=%v", scanner.Bytes(), err)
	}
	return conn, scanner
}

func readObservedJobEvent(t *testing.T, scanner *bufio.Scanner, jobID string) project.DelegateJobEvent {
	t.Helper()
	for polls := 1; scanner.Scan(); polls++ {
		var notification struct {
			Method string `json:"method"`
			Params struct {
				Event project.DelegateJobEvent `json:"event"`
			} `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &notification); err != nil {
			t.Fatal(err)
		}
		if notification.Method == "jobs/event" && notification.Params.Event.JobID == jobID &&
			notification.Params.Event.FromState == string(project.DelegateJobNeedsInput) && notification.Params.Event.State == string(project.DelegateJobQueued) {
			return notification.Params.Event
		}
	}
	t.Fatalf("read event: %v", scanner.Err())
	return project.DelegateJobEvent{}
}

type subscriptionHeapPoint struct {
	subscribers int
	delta       int64
}

func measureSubscriptionHeap(t *testing.T, dbPath, address string, repo *projectsqlite.DelegateJobRepositorySQLite) []subscriptionHeapPoint {
	t.Helper()
	const repetitions = 3
	subscriberCounts := []int{0, 1, 2, 4, 8}
	jobIDs := make([]string, 8)
	cursors := make([]int64, 8)
	for i := range jobIDs {
		jobIDs[i] = fmt.Sprintf("heap-fixture-%d", i)
		seedNeedsInputJob(t, dbPath, jobIDs[i], "synthetic heap question")
		events, err := repo.ListJobEvents(t.Context(), jobIDs[i], 0, jobStdioEventPollLimit)
		if err != nil || len(events) == 0 {
			t.Fatalf("seed heap subscriber %s: %v", jobIDs[i], err)
		}
		cursors[i] = events[len(events)-1].Cursor
	}

	points := make([]subscriptionHeapPoint, 0, len(subscriberCounts))
	for _, n := range subscriberCounts {
		deltas := make([]int64, 0, repetitions)
		for trial := 0; trial < repetitions; trial++ {
			time.Sleep(2 * jobStdioPollInterval)
			baseline := retainedHeapBytes()
			connections := make([]net.Conn, 0, n)
			for i := 0; i < n; i++ {
				conn, _ := subscribeForObservation(t, address, jobIDs[i], cursors[i])
				connections = append(connections, conn)
			}
			time.Sleep(2 * jobStdioPollInterval)
			delta := int64(retainedHeapBytes()) - int64(baseline)
			deltas = append(deltas, delta)
			for _, conn := range connections {
				_ = conn.Close()
			}
			time.Sleep(2 * jobStdioPollInterval)
		}
		sort.Slice(deltas, func(i, j int) bool { return deltas[i] < deltas[j] })
		points = append(points, subscriptionHeapPoint{subscribers: n, delta: deltas[len(deltas)/2]})
	}
	return points
}

func retainedHeapBytes() uint64 {
	runtime.GC()
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func percentileDuration(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	index := int(math.Ceil(p*float64(len(sorted)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sorted) {
		index = len(sorted) - 1
	}
	return sorted[index]
}
