package sqlite_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/symbols"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func TestSymbolsRepositorySQLiteLifecycleAndConcurrency(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "workspace.db")

	db, err := sqlite.Open(dbPath, sqlite.ScopeWorkspace)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	repo := projectsqlite.NewSymbolsRepositorySQLite(db)
	svc := symbols.NewService(repo)

	workDir := t.TempDir()
	f1 := filepath.Join(workDir, "alpha.go")
	f2 := filepath.Join(workDir, "beta.go")
	if err := os.WriteFile(f1, []byte("package p\ntype Alpha struct{}\nfunc Run() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("package p\nfunc Helper() int { return 1 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Concurrent indexing runs must remain safe in WAL mode.
	var wg sync.WaitGroup
	for _, rel := range []string{"alpha.go", "beta.go"} {
		wg.Add(1)
		go func(target string) {
			defer wg.Done()
			if _, err := svc.IndexFiles(ctx, workDir, []string{target}); err != nil {
				t.Errorf("IndexFiles(%s): %v", target, err)
			}
		}(rel)
	}
	wg.Wait()

	list, err := repo.ListSymbolsByFiles(ctx, []string{"alpha.go", "beta.go"})
	if err != nil {
		t.Fatalf("ListSymbolsByFiles: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 indexed symbols, got %+v", list)
	}

	// Delete file and verify cleanup.
	if err := os.Remove(f2); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.IndexFiles(ctx, workDir, []string{"beta.go"}); err != nil {
		t.Fatalf("IndexFiles after delete: %v", err)
	}
	afterDelete, err := repo.ListSymbolsByFiles(ctx, []string{"alpha.go", "beta.go"})
	if err != nil {
		t.Fatalf("ListSymbolsByFiles after delete: %v", err)
	}
	if len(afterDelete) != 2 {
		t.Fatalf("expected 2 symbols after delete, got %+v", afterDelete)
	}

	// Read-only SQLite rejects symbol writes without corrupting data.
	roDB, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	defer roDB.Close()
	roRepo := projectsqlite.NewSymbolsRepositorySQLite(roDB)
	if err := roRepo.ReplaceFileSymbols(ctx, "alpha.go", "hash", afterDelete); err == nil {
		t.Fatal("expected write error on read-only SQLite connection")
	}
}
