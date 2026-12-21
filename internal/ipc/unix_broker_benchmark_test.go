//go:build linux || darwin

package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"sort"
	"testing"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// brokerLatencySample is one end-to-end observation of the subscription broker:
// the publishing mutation had already committed when the clock started, and it
// stopped when the subscribed client decoded the notification from the socket.
type brokerLatencySample struct {
	kind    string
	latency time.Duration
	bytes   int
}

// BenchmarkJobUnixBrokerEventLatency measures the end-to-end latency of the
// job subscription broker. Every step of the cycle commits one real lifecycle
// event through the jobs repository (claim, pause for input, answer) and a
// subscribed Unix client reads its JSON notification from the socket.
//
// The broker polls the durable event feed every 100ms, so each sample is that
// poll interval's propagation delay plus the read, encode, socket and decode
// work; it is not the cost of the mutation. The cycle keeps one job alive so
// the events come from the production transitions instead of a hand-written
// fixture.
func BenchmarkJobUnixBrokerEventLatency(b *testing.B) {
	workspace := b.TempDir()
	dbPath := workspace + "/.pandorx/pandorx.db"
	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		b.Fatalf("open benchmark database: %v", err)
	}
	defer func() { _ = db.Close() }()
	repo := jobs.NewDelegateJobRepositorySQLite(db.DB)
	ctx := context.Background()
	const jobID = "bench-broker-latency"
	if err := repo.Enqueue(ctx, &jobs.DelegateJob{ID: jobID, Role: "implementer", Task: "benchmark subscription"}); err != nil {
		b.Fatalf("enqueue benchmark job: %v", err)
	}
	socketPath := startJobUnixBrokerForTest(b, workspace, dbPath, defaultJobUnixBrokerLimits)
	conn := dialJobUnixBrokerForTest(b, socketPath)
	defer conn.Close()
	reader := json.NewDecoder(conn)
	created, err := repo.ListJobEvents(ctx, jobID, 0, 10)
	if err != nil || len(created) == 0 {
		b.Fatalf("read the enqueue event: %v", err)
	}
	subscribeJobUnixBroker(b, conn, reader, "bench-sub", jobID, created[len(created)-1].Cursor)

	samples := make([]brokerLatencySample, 0, 3*b.N)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		waitPollPhase(i, 0)
		claimed, err := repo.Claim(ctx, "bench-worker", time.Minute)
		if err != nil || claimed == nil || claimed.ID != jobID {
			b.Fatalf("claim = %+v, %v", claimed, err)
		}
		samples = append(samples, awaitBrokerEvent(b, conn, reader, jobs.JobEventCauseClaimed))
		waitPollPhase(i, 1)
		if err := repo.PauseNeedsInput(ctx, leaseOf(claimed), "benchmark question", "", "bench-step"); err != nil {
			b.Fatalf("pause for input: %v", err)
		}
		samples = append(samples, awaitBrokerEvent(b, conn, reader, jobs.JobEventCauseNeedsInput))
		paused, err := repo.Get(ctx, jobID)
		if err != nil {
			b.Fatalf("read paused job: %v", err)
		}
		detail := jobs.CheckpointAnswerDetail{
			CheckpointID: paused.CheckpointID,
			CommandID:    fmt.Sprintf("bench-answer-%d", i),
			AnswerDigest: jobs.AnswerDigest("continue"),
			AnsweredBy:   "bench",
			Surface:      jobs.AnswerSurfaceStdio,
			AnsweredAt:   time.Now().UTC(),
		}
		waitPollPhase(i, 2)
		if err := repo.AnswerInputCheckpoint(ctx, paused, "continue", detail); err != nil {
			b.Fatalf("answer checkpoint: %v", err)
		}
		samples = append(samples, awaitBrokerEvent(b, conn, reader, jobs.JobEventCauseHumanAnswer))
	}
	b.StopTimer()
	reportBrokerLatency(b, samples)
}

// pollPhase spreads commits across the broker poll interval. The client reads
// each event right after the poll that delivered it, so committing the next
// event immediately would always land just after a poll and every sample would
// be the worst case of one full interval. The golden-ratio sequence visits the
// interval evenly, and each event kind is offset by a third so all kinds see
// the same phase distribution. The wait replaces the wait it would otherwise
// do, so wall time per sample stays about one interval.
func waitPollPhase(cycle, kind int) {
	phase := math.Mod((float64(cycle)+float64(kind)/3)*0.6180339887498949, 1)
	time.Sleep(time.Duration(phase * float64(jobStdioPollInterval)))
}

// awaitBrokerEvent reads the next notification from the subscribed socket and
// returns its end-to-end latency. The caller has already committed the event,
// so the clock covers broker propagation and the client decode only.
func awaitBrokerEvent(b *testing.B, conn *net.UnixConn, reader *json.Decoder, wantCause string) brokerLatencySample {
	b.Helper()
	start := time.Now()
	_ = conn.SetReadDeadline(start.Add(5 * time.Second))
	var raw json.RawMessage
	if err := reader.Decode(&raw); err != nil {
		b.Fatalf("decode broker notification: %v", err)
	}
	latency := time.Since(start)
	var notification struct {
		Params struct {
			Event jobs.DelegateJobEvent `json:"event"`
		} `json:"params"`
	}
	if err := json.Unmarshal(raw, &notification); err != nil {
		b.Fatalf("decode broker event: %v", err)
	}
	if got := notification.Params.Event.CauseCode; got != wantCause {
		b.Fatalf("broker event cause = %q, want %q", got, wantCause)
	}
	return brokerLatencySample{kind: wantCause, latency: latency, bytes: len(raw)}
}

// reportBrokerLatency publishes nearest-rank percentiles and the mean
// notification size per event kind. Latencies are reported in milliseconds
// because the poll interval dominates them.
func reportBrokerLatency(b *testing.B, samples []brokerLatencySample) {
	b.Helper()
	kinds := make([]string, 0, 3)
	byKind := make(map[string][]brokerLatencySample)
	for _, sample := range samples {
		if _, seen := byKind[sample.kind]; !seen {
			kinds = append(kinds, sample.kind)
		}
		byKind[sample.kind] = append(byKind[sample.kind], sample)
	}
	for _, kind := range kinds {
		group := byKind[kind]
		sort.Slice(group, func(i, j int) bool { return group[i].latency < group[j].latency })
		bytes := 0
		for _, sample := range group {
			bytes += sample.bytes
		}
		b.ReportMetric(float64(bytes)/float64(len(group)), kind+".bytes")
		for _, p := range []struct {
			name string
			pct  float64
		}{{"p50", 50}, {"p90", 90}, {"p99", 99}} {
			b.ReportMetric(float64(percentileLatency(group, p.pct))/float64(time.Millisecond), kind+"."+p.name+"-ms")
		}
	}
}

// percentileLatency is the nearest-rank percentile of sorted samples.
func percentileLatency(sorted []brokerLatencySample, pct float64) time.Duration {
	rank := int(math.Ceil(pct / 100 * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1].latency
}
