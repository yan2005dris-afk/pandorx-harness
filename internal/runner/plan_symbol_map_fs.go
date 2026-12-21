package runner

import (
	"context"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/codeindex"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/verifier"
)

// PlanSymbolMapFS derives a bounded symbol map from a work item's declared files.
type PlanSymbolMapFS struct{}

func (PlanSymbolMapFS) Resolve(ctx context.Context, workspaceDir, slug string) string {
	if strings.TrimSpace(workspaceDir) == "" || slug == "." || slug == ".." {
		return ""
	}
	store := NewStore(DefaultRoot(workspaceDir))
	item, err := store.ReadWorkItem(ctx, slug)
	if err != nil {
		return ""
	}
	declared := verifier.ExtractDeclaredFiles(item.Plan)
	if len(declared) == 0 {
		return ""
	}
	db, err := sqlite.Open(":memory:", sqlite.ScopeWorkspace)
	if err != nil {
		return ""
	}
	defer db.Close()

	svc := codeindex.NewSymbolsService(codeindex.NewSymbolsRepositorySQLite(db))
	out, err := svc.FormatSymbolMap(ctx, workspaceDir, declared, codeindex.DefaultSymbolMapMaxBytes)
	if err != nil {
		return ""
	}
	return out
}

var _ PlanSymbolMap = PlanSymbolMapFS{}
