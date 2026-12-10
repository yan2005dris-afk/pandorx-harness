package delegate

import (
	"context"
	"os"
	"strconv"
)

// ResultCapacitySaturated is the result code of a background delegation
// diverted to a host-native subagent because the external workers are full.
const ResultCapacitySaturated = "capacity_saturated"

// defaultWorkerConcurrency is the worker's automatic slot ceiling.
const defaultWorkerConcurrency = 5

// WorkerConcurrencyCeiling is how many delegations the external worker runs at
// once: PANDORX_WORKER_CONCURRENCY when set, else 5. The worker, its spawner
// and the saturation check must agree on it.
func WorkerConcurrencyCeiling() int {
	if v, err := strconv.Atoi(os.Getenv("PANDORX_WORKER_CONCURRENCY")); err == nil && v > 0 {
		return v
	}
	return defaultWorkerConcurrency
}

// OverflowRequest asks whether a delegation may run as a host-native subagent.
type OverflowRequest struct {
	Host           string
	Role           string
	Task           string
	Ticket         string
	IdempotencyKey string
}

// NativeOverflowAssignment tells the host which native subagent to spawn and
// which native-fallback reservation to close when it finishes.
type NativeOverflowAssignment struct {
	Host       string `json:"host"`
	Agent      string `json:"agent"`
	FallbackID string `json:"fallback_id"`
	Session    string `json:"session"`
	Cause      string `json:"cause"`
}

// NativeOverflow decides and reserves a diversion to a native subagent. It
// returns ok=false when the project has not authorized overflow.
type NativeOverflow interface {
	Divert(ctx context.Context, req OverflowRequest) (NativeOverflowAssignment, bool, error)
}

// externalSaturated reports whether a new job would have to wait: the running
// jobs plus the queued ones already fill every worker slot.
func externalSaturated(ctx context.Context, jobs JobStore) bool {
	queued, err := jobs.CountQueued(ctx)
	if err != nil {
		return false
	}
	return activeRunnersCount(ctx, jobs)+queued >= WorkerConcurrencyCeiling()
}
