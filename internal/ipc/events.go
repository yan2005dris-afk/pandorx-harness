package ipc

import (
	"context"
	"fmt"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// ListDurableJobEventsFromDB lists the durable lifecycle events of a job,
// ordered by cursor, from the given database path.
func ListDurableJobEventsFromDB(ctx context.Context, dbPath, jobID string, after int64, limit int) ([]project.DelegateJobEvent, error) {
	db, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open project database: %w", err)
	}
	defer db.Close()
	return projectsqlite.NewDelegateJobRepositorySQLite(db.DB).ListJobEvents(ctx, jobID, after, limit)
}

func listDurableJobEventsFromDB(ctx context.Context, dbPath, jobID string, after int64, limit int) ([]project.DelegateJobEvent, error) {
	return ListDurableJobEventsFromDB(ctx, dbPath, jobID, after, limit)
}
