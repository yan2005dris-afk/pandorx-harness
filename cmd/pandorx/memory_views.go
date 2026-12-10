package main

import (
	"context"
	"fmt"
	"io"

	projectfs "github.com/yan2005dris-afk/pandorx/internal/project/adapters/fs"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func refreshProjectMemoryViews(ctx context.Context, workspace string) (bool, error) {
	db, err := openRecordProject(workspace)
	if err != nil {
		return false, fmt.Errorf("memory mirror: open project database: %w", err)
	}
	defer db.Close()
	return regenerateProjectMemoryViews(ctx, workspace, db)
}

func regenerateProjectMemoryViews(ctx context.Context, workspace string, db *platsqlite.DB) (bool, error) {
	repository := projectsqlite.NewProjectRepositorySQLite(db)
	service := knowledge.NewMemoryMirrorService(repository, &projectfs.MirrorWriterFS{})
	return service.Regenerate(ctx, workspace)
}

func reportMemoryViewFailure(out io.Writer, err error) {
	if err == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "warning: project memory was saved, but generated views could not be refreshed: %v\n", err)
}
