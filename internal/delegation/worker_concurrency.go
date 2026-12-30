package delegation

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const defaultWorkerConcurrency = 5

// WorkerConcurrencyRequest describes which approved worker concurrency path
// should be resolved. A queue-scaled request is used by ephemeral autostart
// and always resolves to one slot.
type WorkerConcurrencyRequest struct {
	Flag         string
	Queued       int
	ScaleToQueue bool
}

// ResolveWorkerConcurrency is the shared source of truth for the worker flag,
// detached worker sizing, and the external capacity ceiling. An unset or auto
// flag uses PANDORX_WORKER_CONCURRENCY (default 5); explicit values clamp at
// one, while an autostarted one-shot worker always takes one slot.
func ResolveWorkerConcurrency(request WorkerConcurrencyRequest) (int, error) {
	ceiling := WorkerConcurrencyCeiling()
	if request.ScaleToQueue {
		return 1, nil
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

// workerConcurrencyCeiling applies the configured global scheduling limit to
// the automatic process ceiling without changing manual worker flags.
func workerConcurrencyCeiling(globalLimit int) int {
	ceiling := WorkerConcurrencyCeiling()
	if globalLimit > 0 && globalLimit < ceiling {
		return globalLimit
	}
	return ceiling
}

// WorkerConcurrencyCeiling returns the configured automatic slot ceiling.
// Invalid or nonpositive environment values retain the historical default.
func WorkerConcurrencyCeiling() int {
	if v, err := strconv.Atoi(os.Getenv("PANDORX_WORKER_CONCURRENCY")); err == nil && v > 0 {
		return v
	}
	return defaultWorkerConcurrency
}
