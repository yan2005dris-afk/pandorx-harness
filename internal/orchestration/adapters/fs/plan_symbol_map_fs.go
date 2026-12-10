package fs

import (
	"context"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/artifacts"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/gates"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/symbols"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// PlanSymbolMapFS derives a bounded symbol map from a work item's declared files.
type PlanSymbolMapFS struct{}

func (PlanSymbolMapFS) Resolve(ctx context.Context, workspaceDir, slug string) string {
	if strings.TrimSpace(workspaceDir) == "" || slug == "." || slug == ".." {
		return ""
	}
	store := artifacts.NewStore(artifacts.DefaultRoot(workspaceDir))
	item, err := store.ReadWorkItem(ctx, slug)
	if err != nil {
		return ""
	}
	declared := gates.ExtractDeclaredFiles(item.Plan)
	if len(declared) == 0 {
		return ""
	}
	db, err := platsqlite.Open(":memory:", platsqlite.ScopeWorkspace)
	if err != nil {
		return ""
	}
	defer db.Close()

	svc := symbols.NewService(projectsqlite.NewSymbolsRepositorySQLite(db))
	out, err := svc.FormatSymbolMap(ctx, workspaceDir, declared, symbols.DefaultSymbolMapMaxBytes)
	if err != nil {
		return ""
	}
	return out
}

var _ delegate.PlanSymbolMap = PlanSymbolMapFS{}
