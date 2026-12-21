package delegation

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const defaultWorkerConcurrency = 5

// WorkerConcurrencyRequest describes which approved worker concurrency path
// should be resolved. A queue scaling request preserves the spawner's existing
// rule of using the configured ceiling for queued work and one slot
// when the queue is empty.
type WorkerConcurrencyRequest struct {
	Flag         string
	Queued       int
	ScaleToQueue bool
}

// ResolveWorkerConcurrency is the shared source of truth for the worker flag,
// detached worker sizing, and the external capacity ceiling. An unset or auto
// flag uses PANDORX_WORKER_CONCURRENCY (default 5); explicit values clamp at
// one, while queued work scales to the ceiling without exceeding it.
func ResolveWorkerConcurrency(request WorkerConcurrencyRequest) (int, error) {
	ceiling := WorkerConcurrencyCeiling()
	if request.ScaleToQueue {
		if request.Queued < 1 {
			return 1, nil
		}
		return ceiling, nil
	}

	flag := strings.TrimSpace(strings.ToLower(request.Flag))
	if flag == "" || flag == "auto" {
		return ceiling, nil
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

// WorkerConcurrencyCeiling returns the configured automatic slot ceiling.
// Invalid or nonpositive environment values retain the historical default.
func WorkerConcurrencyCeiling() int {
	if v, err := strconv.Atoi(os.Getenv("PANDORX_WORKER_CONCURRENCY")); err == nil && v > 0 {
		return v
	}
	return defaultWorkerConcurrency
}
