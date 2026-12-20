package ipc

import (
	"context"
	"os"
	"path/filepath"

	delegate_jobs "github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// leaseOf builds the lease a worker holds after claiming job.
func leaseOf(job *project.DelegateJob) delegate_jobs.Lease {
	return delegate_jobs.Lease{JobID: job.ID, WorkerID: job.ClaimedBy, Generation: job.LeaseGeneration, AttemptID: job.AttemptID}
}

// listDurableJobEvents resolves the workspace database like the CLI does.
func listDurableJobEvents(ctx context.Context, workspace, jobID string, after int64, limit int) ([]project.DelegateJobEvent, error) {
	return ListDurableJobEventsFromDB(ctx, workerDBPath(workspace), jobID, after, limit)
}

// workerDBPath mirrors the CLI helper used by the moved IPC tests.
func workerDBPath(workspace string) string {
	if env := os.Getenv("PANDORX_DB"); env != "" {
		return env
	}
	path, err := storage.ProjectDBPath(workspace)
	if err != nil {
		return filepath.Join(workspace, ".pandorx", "pandorx.db")
	}
	return path
}
