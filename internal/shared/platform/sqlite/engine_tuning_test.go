package sqlite_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// pragmaInt reads an integer PRAGMA of the open connection.
func pragmaInt(t *testing.T, db *sqlite.DB, name string) int64 {
	t.Helper()
	var value int64
	if err := db.QueryRow("PRAGMA " + name + ";").Scan(&value); err != nil {
		t.Fatalf("PRAGMA %s: %v", name, err)
	}
	return value
}

// TestOpenAppliesDefaultTuning pins the documented PRAGMAs on a file
// database: a 64 MiB cache, a 256 MiB mmap window and temporary tables in
// memory.
func TestOpenAppliesDefaultTuning(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "tuned.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if got := pragmaInt(t, db, "cache_size"); got != -64*1024 {
		t.Errorf("cache_size = %d, want -65536", got)
	}
	if got := pragmaInt(t, db, "mmap_size"); got != 256<<20 {
		t.Errorf("mmap_size = %d, want %d", got, 256<<20)
	}
	if got := pragmaInt(t, db, "temp_store"); got != 2 { // 2 = MEMORY
		t.Errorf("temp_store = %d, want 2 (MEMORY)", got)
	}
	if got := pragmaInt(t, db, "busy_timeout"); got != 5000 {
		t.Errorf("busy_timeout = %d, want the unchanged 5000", got)
	}
}

// TestOpenWithoutTuningKeepsEngineDefaults proves a zero Tuning reproduces the
// "before" of a measurement.
func TestOpenWithoutTuningKeepsEngineDefaults(t *testing.T) {
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: filepath.Join(t.TempDir(), "untuned.db"), Tuning: &sqlite.SQLiteTuning{}})
	if err != nil {
		t.Fatalf("OpenWithConfig: %v", err)
	}
	defer db.Close()

	if got := pragmaInt(t, db, "cache_size"); got != -2000 {
		t.Errorf("cache_size = %d, want the engine default -2000", got)
	}
	if got := pragmaInt(t, db, "mmap_size"); got != 0 {
		t.Errorf("mmap_size = %d, want the engine default 0", got)
	}
	if got := pragmaInt(t, db, "temp_store"); got != 0 {
		t.Errorf("temp_store = %d, want the engine default 0", got)
	}
}

// TestOpenInMemorySkipsMMap proves an in-memory database keeps the cache and
// temp tuning but asks for no mapping: there is no file to map.
func TestOpenInMemorySkipsMMap(t *testing.T) {
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: ":memory:"})
	if err != nil {
		t.Fatalf("OpenWithConfig: %v", err)
	}
	defer db.Close()

	if got := pragmaInt(t, db, "cache_size"); got != -64*1024 {
		t.Errorf("cache_size = %d, want -65536", got)
	}
	// An in-memory database has no file to map: SQLite reports no mmap_size.
	var mmap int64
	err = db.QueryRow("PRAGMA mmap_size;").Scan(&mmap)
	if err == nil && mmap != 0 {
		t.Errorf("mmap_size = %d, want 0 for :memory:", mmap)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("PRAGMA mmap_size on :memory: = %v", err)
	}
}

// TestOpenRejectsInvalidTuning proves a free-form temp_store never reaches the
// connection string.
func TestOpenRejectsInvalidTuning(t *testing.T) {
	_, err := sqlite.OpenWithConfig(sqlite.Config{Path: filepath.Join(t.TempDir(), "bad.db"), Tuning: &sqlite.SQLiteTuning{TempStore: "MEMORY)&_pragma=foreign_keys(OFF"}})
	if err == nil {
		t.Fatal("OpenWithConfig accepted a temp_store that is not MEMORY or FILE")
	}
}

// TestMaintainCheckpointsAndIsIdempotent proves maintenance folds the WAL back
// and can run twice; after closing no -wal file is left.
func TestMaintainCheckpointsAndIsIdempotent(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "maintained.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO project_decisions (id, category, title, payload, updated_at) VALUES ('d1', 'decision', 'title', '{}', CURRENT_TIMESTAMP);`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := os.Stat(dbPath + "-wal"); err != nil {
		t.Fatalf("the write left no WAL file: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := db.Maintain(ctx); err != nil {
			t.Fatalf("Maintain #%d: %v", i+1, err)
		}
	}
	if info, err := os.Stat(dbPath + "-wal"); err == nil && info.Size() != 0 {
		t.Errorf("WAL still has %d bytes after the checkpoint", info.Size())
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(dbPath + "-wal"); !os.IsNotExist(err) {
		t.Errorf("a -wal file survived the close: %v", err)
	}
}

// TestMaintainDoesNothingReadOnly proves a read-only database is never
// written by maintenance or close.
func TestMaintainDoesNothingReadOnly(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "readonly.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	before := hashFile(t, dbPath)

	ro, err := sqlite.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	if err := ro.Maintain(context.Background()); err != nil {
		t.Fatalf("Maintain read-only: %v", err)
	}
	if err := ro.Close(); err != nil {
		t.Fatalf("Close read-only: %v", err)
	}
	if after := hashFile(t, dbPath); after != before {
		t.Fatal("maintenance wrote to a read-only database")
	}
}

// TestMaintainInMemoryIsNoOp proves an in-memory database skips maintenance.
func TestMaintainInMemoryIsNoOp(t *testing.T) {
	db, err := sqlite.OpenWithConfig(sqlite.Config{Path: ":memory:"})
	if err != nil {
		t.Fatalf("OpenWithConfig: %v", err)
	}
	defer db.Close()
	if err := db.Maintain(context.Background()); err != nil {
		t.Fatalf("Maintain :memory:: %v", err)
	}
}

func hashFile(t *testing.T, path string) [32]byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return sha256.Sum256(content)
}

// BenchmarkMemorySearch measures a representative FTS5 query with bm25 over a
// temporary knowledge database of 100k items, tuned against untuned, so the
// PRAGMA change has a reproducible before/after.
func BenchmarkMemorySearch(b *testing.B) {
	for _, tc := range []struct {
		name   string
		tuning *sqlite.SQLiteTuning
	}{
		{name: "tuned", tuning: nil},
		{name: "untuned", tuning: &sqlite.SQLiteTuning{}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			dbPath := filepath.Join(b.TempDir(), "bench.db")
			db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Scope: sqlite.ScopeKnowledge, Tuning: tc.tuning})
			if err != nil {
				b.Fatalf("OpenWithConfig: %v", err)
			}
			defer db.Close()
			seedBenchItems(b, db)

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var found int
				rows, err := db.Query(`SELECT rowid FROM bench_fts WHERE bench_fts MATCH 'needle' ORDER BY rank LIMIT 10;`)
				if err != nil {
					b.Fatalf("search: %v", err)
				}
				for rows.Next() {
					found++
				}
				if err := rows.Close(); err != nil {
					b.Fatalf("close rows: %v", err)
				}
				if found != 10 {
					b.Fatalf("found %d rows, want 10", found)
				}
			}
		})
	}
}

// seedBenchItems creates and fills the FTS table outside the measured loop.
func seedBenchItems(b *testing.B, db *sqlite.DB) {
	b.Helper()
	if _, err := db.Exec(`CREATE VIRTUAL TABLE bench_fts USING fts5(body);`); err != nil {
		b.Fatalf("create fts: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		b.Fatalf("begin: %v", err)
	}
	stmt, err := tx.Prepare(`INSERT INTO bench_fts (body) VALUES (?);`)
	if err != nil {
		b.Fatalf("prepare: %v", err)
	}
	for i := 0; i < 100000; i++ {
		body := fmt.Sprintf("memory %d about sqlite tuning and provider sessions", i)
		if i%1000 == 0 {
			body += " needle"
		}
		if _, err := stmt.Exec(body); err != nil {
			b.Fatalf("insert %d: %v", i, err)
		}
	}
	if err := stmt.Close(); err != nil {
		b.Fatalf("close stmt: %v", err)
	}
	if err := tx.Commit(); err != nil {
		b.Fatalf("commit: %v", err)
	}
}

// BenchmarkWorkspaceScan measures a full scan of a 50 MiB workspace table,
// the read pattern of listing lineages and jobs: it is the workload where the
// page cache and the mmap window matter.
func BenchmarkWorkspaceScan(b *testing.B) {
	for _, tc := range []struct {
		name   string
		tuning *sqlite.SQLiteTuning
	}{
		{name: "tuned", tuning: nil},
		{name: "untuned", tuning: &sqlite.SQLiteTuning{}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			dbPath := filepath.Join(b.TempDir(), "scan.db")
			db, err := sqlite.OpenWithConfig(sqlite.Config{Path: dbPath, Tuning: tc.tuning})
			if err != nil {
				b.Fatalf("OpenWithConfig: %v", err)
			}
			defer db.Close()
			seedScanItems(b, db)

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var found int
				if err := db.QueryRow(`SELECT COUNT(*) FROM scan_items WHERE body LIKE '%needle%';`).Scan(&found); err != nil {
					b.Fatalf("scan: %v", err)
				}
				if found != 50 {
					b.Fatalf("found %d rows, want 50", found)
				}
			}
		})
	}
}

// seedScanItems fills a 50 MiB table outside the measured loop.
func seedScanItems(b *testing.B, db *sqlite.DB) {
	b.Helper()
	if _, err := db.Exec(`CREATE TABLE scan_items (id INTEGER PRIMARY KEY, kind TEXT, body TEXT);`); err != nil {
		b.Fatalf("create table: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		b.Fatalf("begin: %v", err)
	}
	stmt, err := tx.Prepare(`INSERT INTO scan_items (kind, body) VALUES ('memory', ?);`)
	if err != nil {
		b.Fatalf("prepare: %v", err)
	}
	padding := strings.Repeat("x", 1000)
	for i := 0; i < 50000; i++ {
		body := fmt.Sprintf("row %d %s", i, padding)
		if i%1000 == 0 {
			body += "needle"
		}
		if _, err := stmt.Exec(body); err != nil {
			b.Fatalf("insert %d: %v", i, err)
		}
	}
	if err := stmt.Close(); err != nil {
		b.Fatalf("close stmt: %v", err)
	}
	if err := tx.Commit(); err != nil {
		b.Fatalf("commit: %v", err)
	}
}
