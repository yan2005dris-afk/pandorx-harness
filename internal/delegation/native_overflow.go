package delegation

import (
	"context"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
)

// externalSaturated reports whether a new job would have to wait: the running
// jobs plus the queued ones already fill every worker slot.
func externalSaturated(ctx context.Context, jobs runner.DelegateJobStore) bool {
	queued, err := jobs.CountQueued(ctx)
	if err != nil {
		return false
	}
	return activeRunnersCount(ctx, jobs)+queued >= WorkerConcurrencyCeiling()
}
