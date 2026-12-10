package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/symbols"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// SymbolsRepositorySQLite persists incremental AST symbol entries in the
// workspace SQLite database (`workspace_symbols`).
type SymbolsRepositorySQLite struct {
	db *platsqlite.DB
}

var _ symbols.Repository = (*SymbolsRepositorySQLite)(nil)

// NewSymbolsRepositorySQLite creates a SymbolsRepositorySQLite backed by db.
func NewSymbolsRepositorySQLite(db *platsqlite.DB) *SymbolsRepositorySQLite {
	return &SymbolsRepositorySQLite{db: db}
}

// GetFileHash returns the stored SHA-256 hash for filePath, if present.
func (r *SymbolsRepositorySQLite) GetFileHash(ctx context.Context, filePath string) (string, bool, error) {
	if r == nil || r.db == nil {
		return "", false, fmt.Errorf("symbols repository sqlite: db is not open")
	}
	var hash string
	err := r.db.QueryRowContext(ctx, "SELECT file_sha256 FROM workspace_symbols WHERE file_path = ? LIMIT 1;", filePath).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("symbols repository sqlite: get file hash %q: %w", filePath, err)
	}
	return hash, true, nil
}

// ReplaceFileSymbols atomically replaces all indexed symbols for filePath.
func (r *SymbolsRepositorySQLite) ReplaceFileSymbols(ctx context.Context, filePath, fileHash string, entries []symbols.SymbolEntry) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("symbols repository sqlite: db is not open")
	}
	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM workspace_symbols WHERE file_path = ?;", filePath); err != nil {
			return fmt.Errorf("delete symbols for %q: %w", filePath, err)
		}
		if len(entries) == 0 {
			return nil
		}
		const insertSQL = `
INSERT INTO workspace_symbols (
	file_path, symbol_name, kind, receiver, signature, start_line, end_line, file_sha256, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);`
		now := time.Now().UTC()
		for _, e := range entries {
			ts := e.UpdatedAt
			if ts.IsZero() {
				ts = now
			}
			hash := e.FileSHA256
			if hash == "" {
				hash = fileHash
			}
			if _, err := tx.ExecContext(ctx, insertSQL,
				filePath, e.SymbolName, e.Kind, e.Receiver, e.Signature,
				e.StartLine, e.EndLine, hash, ts,
			); err != nil {
				return fmt.Errorf("insert symbol %q for %q: %w", e.SymbolName, filePath, err)
			}
		}
		return nil
	})
}

// DeleteFileSymbols removes all indexed symbols belonging to filePath.
func (r *SymbolsRepositorySQLite) DeleteFileSymbols(ctx context.Context, filePath string) error {
	if r == nil || r.db == nil {
		return fmt.Errorf("symbols repository sqlite: db is not open")
	}
	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM workspace_symbols WHERE file_path = ?;", filePath); err != nil {
			return fmt.Errorf("delete symbols for %q: %w", filePath, err)
		}
		return nil
	})
}

// ListSymbolsByFiles returns indexed symbols for filePaths ordered deterministically.
func (r *SymbolsRepositorySQLite) ListSymbolsByFiles(ctx context.Context, filePaths []string) ([]symbols.SymbolEntry, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("symbols repository sqlite: db is not open")
	}
	if len(filePaths) == 0 {
		return nil, nil
	}

	placeholders := make([]string, len(filePaths))
	args := make([]any, len(filePaths))
	for i, p := range filePaths {
		placeholders[i] = "?"
		args[i] = p
	}

	query := fmt.Sprintf(`
SELECT file_path, symbol_name, kind, receiver, signature, start_line, end_line, file_sha256, updated_at
FROM workspace_symbols
WHERE file_path IN (%s)
ORDER BY file_path ASC, start_line ASC, symbol_name ASC;`, strings.Join(placeholders, ","))

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("symbols repository sqlite: list symbols: %w", err)
	}
	defer rows.Close()

	var out []symbols.SymbolEntry
	for rows.Next() {
		var e symbols.SymbolEntry
		if err := rows.Scan(
			&e.FilePath, &e.SymbolName, &e.Kind, &e.Receiver, &e.Signature,
			&e.StartLine, &e.EndLine, &e.FileSHA256, &e.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("symbols repository sqlite: scan symbol: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// LookupSymbols returns symbols whose name contains the query string,
// optionally filtered by kind. An empty kind matches all.
func (r *SymbolsRepositorySQLite) LookupSymbols(ctx context.Context, symbol, kind string) ([]symbols.SymbolEntry, error) {
	if r == nil || r.db == nil {
		return nil, fmt.Errorf("symbols repository sqlite: db is not open")
	}
	if strings.TrimSpace(symbol) == "" {
		return nil, nil
	}

	query := `
SELECT file_path, symbol_name, kind, receiver, signature, start_line, end_line, file_sha256, updated_at
FROM workspace_symbols
WHERE symbol_name LIKE ?`
	args := []any{"%" + symbol + "%"}

	if strings.TrimSpace(kind) != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY symbol_name ASC, file_path ASC, start_line ASC;`

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("symbols repository sqlite: lookup symbols: %w", err)
	}
	defer rows.Close()

	var out []symbols.SymbolEntry
	for rows.Next() {
		var e symbols.SymbolEntry
		if err := rows.Scan(
			&e.FilePath, &e.SymbolName, &e.Kind, &e.Receiver, &e.Signature,
			&e.StartLine, &e.EndLine, &e.FileSHA256, &e.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("symbols repository sqlite: scan symbol: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
