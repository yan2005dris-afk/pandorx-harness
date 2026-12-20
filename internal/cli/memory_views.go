package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
	"github.com/yan2005dris-afk/pandorx/internal/project"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

func refreshProjectMemoryViews(ctx context.Context, workspace string) (bool, error) {
	db, err := openRecordProject(workspace)
	if err != nil {
		return false, fmt.Errorf("memory mirror: open project database: %w", err)
	}
	defer db.Close()
	return regenerateProjectMemoryViews(ctx, workspace, db)
}

func regenerateProjectMemoryViews(ctx context.Context, workspace string, db *sqlite.DB) (bool, error) {
	repository := project.NewProjectRepositorySQLite(db)
	service := memory.NewMemoryMirrorService(repository, &memory.MirrorWriterFS{})
	return service.Regenerate(ctx, workspace)
}

func reportMemoryViewFailure(out io.Writer, err error) {
	if err == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "warning: project memory was saved, but generated views could not be refreshed: %v\n", err)
}
