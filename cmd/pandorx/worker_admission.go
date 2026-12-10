package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	orchdelegate "github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// defaultMinFreeMemMB is the free memory a new job needs before it is claimed.
	defaultMinFreeMemMB = 2048
)

// resolveWorkerConcurrency turns --concurrency into a slot count: "auto" (or
// empty) uses orchdelegate.WorkerConcurrencyCeiling; a number
// is used as-is, clamped to at least one.
func resolveWorkerConcurrency(flag string) (int, error) {
	flag = strings.TrimSpace(strings.ToLower(flag))
	if flag == "" || flag == "auto" {
		// Shared with the saturation check of the delegation service.
		return orchdelegate.WorkerConcurrencyCeiling(), nil
	}
	n, err := strconv.Atoi(flag)
	if err != nil {
		return 0, fmt.Errorf("worker: --concurrency must be \"auto\" or a number, got %q", flag)
	}
	if n < 1 {
		n = 1
	}
	return n, nil
}

// minFreeMemBytes reads the admission reserve from PANDORX_WORKER_MIN_FREE_MB.
func minFreeMemBytes() int64 {
	mb := int64(defaultMinFreeMemMB)
	if v, err := strconv.ParseInt(os.Getenv("PANDORX_WORKER_MIN_FREE_MB"), 10, 64); err == nil && v >= 0 {
		mb = v
	}
	return mb << 20
}

// admissionGate decides whether a worker slot may claim one more job. Agents
// run well in parallel, but test runs inside them can exhaust RAM, so a new
// job is admitted only while free memory stays above the reserve. A job that
// is already running is never interrupted, and with nothing running one job
// is always admitted so the queue cannot stall.
type admissionGate struct {
	mu        sync.Mutex
	running   int
	reserve   int64
	available func() (int64, error)
	pollEvery time.Duration
	onHold    func(free, reserve int64)
}

func newAdmissionGate(reserve int64, available func() (int64, error)) *admissionGate {
	return &admissionGate{reserve: reserve, available: available, pollEvery: 2 * time.Second}
}

// admit reports whether one more job may start now. Callers hold g.mu.
func (g *admissionGate) admit() bool {
	if g.running == 0 || g.reserve <= 0 {
		return true
	}
	free, err := g.available()
	if err != nil {
		return true // no memory data: only the slot ceiling applies
	}
	if free >= g.reserve {
		return true
	}
	if g.onHold != nil {
		g.onHold(free, g.reserve)
	}
	return false
}

// acquire blocks until a job may start, then counts it as running.
func (g *admissionGate) acquire(ctx context.Context) error {
	for {
		g.mu.Lock()
		if g.admit() {
			g.running++
			g.mu.Unlock()
			return nil
		}
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(g.pollEvery):
		}
	}
}

// release returns a slot taken by acquire.
func (g *admissionGate) release() {
	g.mu.Lock()
	if g.running > 0 {
		g.running--
	}
	g.mu.Unlock()
}

// newWorkerAdmissionGate builds the gate the worker uses: the system's free
// memory, the configured reserve, and a hold notice at most every 30 seconds.
func newWorkerAdmissionGate(cmd interface{ ErrOrStderr() io.Writer }) *admissionGate {
	gate := newAdmissionGate(minFreeMemBytes(), systemMemAvailable)
	var last time.Time
	gate.onHold = func(free, reserve int64) {
		if time.Since(last) < 30*time.Second {
			return
		}
		last = time.Now()
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "worker: holding new jobs, %d MiB free < %d MiB reserve (%d running)\n", free>>20, reserve>>20, gate.running)
	}
	return gate
}

// systemMemAvailable reads MemAvailable from /proc/meminfo (Linux only).
func systemMemAvailable() (int64, error) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, err
	}
	return parseMemAvailable(string(data))
}

func parseMemAvailable(meminfo string) (int64, error) {
	sc := bufio.NewScanner(strings.NewReader(meminfo))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "MemAvailable:" {
			kb, err := strconv.ParseInt(fields[1], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("meminfo: %w", err)
			}
			return kb << 10, nil
		}
	}
	return 0, errors.New("meminfo: MemAvailable not found")
}
