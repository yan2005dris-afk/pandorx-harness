package delegate_jobs

import (
	"context"
	"errors"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// Execution-run repository errors. Conflicts are sentinels so a caller can
// tell a replay from a key reused for another request.
var (
	ErrRunNotFound            = errors.New("execution run not found")
	ErrRunIdempotencyConflict = errors.New("execution run idempotency key reused with a different request")
	ErrRunApprovalConflict    = errors.New("execution run approval already authorized another run")
	ErrRunGenerationConflict  = errors.New("execution run generation conflict")
)

// RunRepository is the port for the durable ExecutionRun row. It is implemented
// by the SQLite adapter in internal/project/adapters/sqlite.
type RunRepository interface {
	// Create inserts the run once. A replay of the same key and request hash
	// returns the stored run with created=false; another hash under the same
	// key or a consumed approval is a typed conflict.
	Create(ctx context.Context, run *project.ExecutionRun) (project.ExecutionRun, bool, error)

	// Get returns the run by id, or ErrRunNotFound.
	Get(ctx context.Context, id string) (project.ExecutionRun, error)

	// ListByTask returns the runs of a task, newest first.
	ListByTask(ctx context.Context, taskSlug string) ([]project.ExecutionRun, error)

	// Transition applies a CAS on (state, generation) and increments
	// generation. A request whose target equals the expected state is a no-op
	// that verifies the generation without incrementing. A loser gets
	// ErrRunGenerationConflict and can observe the winner with Get.
	Transition(ctx context.Context, id string, from project.RunState, generation int64, to project.RunState, at time.Time) (project.ExecutionRun, error)
}
