package codeindex_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/codeindex"
)

type memSymbolRepo struct {
	hashes  map[string]string
	entries map[string][]codeindex.SymbolEntry
	writes  int
	deletes int
}

func newMemSymbolRepo() *memSymbolRepo {
	return &memSymbolRepo{
		hashes:  make(map[string]string),
		entries: make(map[string][]codeindex.SymbolEntry),
	}
}

func (m *memSymbolRepo) GetFileHash(_ context.Context, filePath string) (string, bool, error) {
	h, ok := m.hashes[filePath]
	return h, ok, nil
}

func (m *memSymbolRepo) ReplaceFileSymbols(_ context.Context, filePath, fileHash string, entries []codeindex.SymbolEntry) error {
	m.writes++
	m.hashes[filePath] = fileHash
	cp := append([]codeindex.SymbolEntry(nil), entries...)
	m.entries[filePath] = cp
	return nil
}

func (m *memSymbolRepo) DeleteFileSymbols(_ context.Context, filePath string) error {
	m.deletes++
	delete(m.hashes, filePath)
	delete(m.entries, filePath)
	return nil
}

func (m *memSymbolRepo) ListSymbolsByFiles(_ context.Context, filePaths []string) ([]codeindex.SymbolEntry, error) {
	var out []codeindex.SymbolEntry
	for _, p := range filePaths {
		out = append(out, m.entries[p]...)
	}
	return out, nil
}

func (m *memSymbolRepo) LookupSymbols(_ context.Context, symbol, kind string) ([]codeindex.SymbolEntry, error) {
	var out []codeindex.SymbolEntry
	for _, entries := range m.entries {
		for _, e := range entries {
			if !strings.Contains(e.SymbolName, symbol) {
				continue
			}
			if kind != "" && e.Kind != kind {
				continue
			}
			out = append(out, e)
		}
	}
	return out, nil
}

func TestExtractGoSymbolsAndIncrementalIndex(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	src := `package sample

const DefaultLimit = 10

type Store interface {
	Get(id string) (string, error)
}

type Engine struct {
	name string
}

func NewEngine(name string) *Engine {
	return &Engine{name: name}
}

func (e *Engine) Run(ctx context.Context) error {
	return nil
}
`
	goodPath := filepath.Join(root, "pkg", "sample.go")
	if err := os.MkdirAll(filepath.Dir(goodPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(goodPath, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	badPath := filepath.Join(root, "pkg", "broken.go")
	if err := os.WriteFile(badPath, []byte("package sample\nfunc Broken("), 0o644); err != nil {
		t.Fatal(err)
	}

	repo := newMemSymbolRepo()
	svc := codeindex.NewSymbolsService(repo)

	res, err := svc.IndexFiles(ctx, root, []string{"pkg/sample.go", "pkg/broken.go"})
	if err != nil {
		t.Fatalf("IndexFiles: %v", err)
	}
	if res.Indexed != 1 || res.Skipped != 1 || len(res.Errors) != 1 {
		t.Fatalf("unexpected first index result: %+v", res)
	}

	// Unchanged file must not be re-parsed/re-written.
	res2, err := svc.IndexFiles(ctx, root, []string{"pkg/sample.go"})
	if err != nil {
		t.Fatalf("second IndexFiles: %v", err)
	}
	if res2.Indexed != 0 || res2.Skipped != 1 || repo.writes != 1 {
		t.Fatalf("expected incremental skip on unchanged hash, got res=%+v writes=%d", res2, repo.writes)
	}

	// Deleted file must be purged from the index.
	if err := os.Remove(goodPath); err != nil {
		t.Fatal(err)
	}
	res3, err := svc.IndexFiles(ctx, root, []string{"pkg/sample.go"})
	if err != nil {
		t.Fatalf("delete IndexFiles: %v", err)
	}
	if res3.Removed != 1 || repo.deletes != 1 {
		t.Fatalf("expected deleted file cleanup, got res=%+v deletes=%d", res3, repo.deletes)
	}
}

func TestIndexFilesRejectsTraversalAndFormatsBoundedMap(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	src := "package p\nfunc Alpha() {}\nfunc Beta() {}\n"
	p := filepath.Join(root, "a.go")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := codeindex.NewSymbolsService(newMemSymbolRepo())
	if _, err := svc.IndexFiles(ctx, root, []string{"../escape.go"}); err == nil {
		t.Fatal("expected error on path traversal")
	}

	block, err := svc.FormatSymbolMap(ctx, root, []string{"a.go", "README.md"}, 4096)
	if err != nil {
		t.Fatalf("FormatSymbolMap: %v", err)
	}
	if !strings.Contains(block, "a.go:2-2") || !strings.Contains(block, "func Alpha()") {
		t.Fatalf("unexpected symbol map:\n%s", block)
	}
}
