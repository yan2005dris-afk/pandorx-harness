package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const legacyMemoryRemovalVersion = 3

type legacyMemoriesExport struct {
	SchemaVersion int                      `json:"schema_version"`
	ExportedAt    time.Time                `json:"exported_at"`
	Columns       []string                 `json:"columns"`
	Rows          []map[string]interface{} `json:"rows"`
}

// migrateLegacyMemoryTablesTx removes the abandoned memories stores. If the
// legacy memories table still has data, it exports every column and row before
// returning an error so the enclosing schema transaction rolls back.
func migrateLegacyMemoryTablesTx(ctx context.Context, tx *sql.Tx, databasePath string) error {
	hasMemories, err := tableExistsTx(ctx, tx, "memories")
	if err != nil {
		return fmt.Errorf("inspect legacy memories table: %w", err)
	}
	if hasMemories {
		var count int64
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM memories").Scan(&count); err != nil {
			return fmt.Errorf("count legacy memories: %w", err)
		}
		if count > 0 {
			exportPath, err := exportLegacyMemories(ctx, tx, databasePath)
			if err != nil {
				return fmt.Errorf("export %d legacy memories before aborting migration: %w", count, err)
			}
			return fmt.Errorf("legacy memories table contains %d rows; exported to %s; migration aborted", count, exportPath)
		}
	}

	for _, trigger := range []string{"trg_memories_ai", "trg_memories_au", "trg_memories_ad"} {
		if _, err := tx.ExecContext(ctx, "DROP TRIGGER IF EXISTS \""+trigger+"\""); err != nil {
			return fmt.Errorf("drop legacy memory trigger %s: %w", trigger, err)
		}
	}
	for _, table := range []string{"memories_fts", "memories", "vector_embeddings"} {
		if _, err := tx.ExecContext(ctx, "DROP TABLE IF EXISTS \""+table+"\""); err != nil {
			return fmt.Errorf("drop legacy memory table %s: %w", table, err)
		}
	}
	return nil
}

func exportLegacyMemories(ctx context.Context, tx *sql.Tx, databasePath string) (string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT * FROM memories")
	if err != nil {
		return "", fmt.Errorf("read legacy memories: %w", err)
	}
	columns, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return "", fmt.Errorf("read legacy memory columns: %w", err)
	}
	export := legacyMemoriesExport{
		SchemaVersion: legacyMemoryRemovalVersion,
		ExportedAt:    time.Now().UTC(),
		Columns:       columns,
		Rows:          make([]map[string]interface{}, 0),
	}
	for rows.Next() {
		values := make([]interface{}, len(columns))
		dest := make([]interface{}, len(columns))
		for i := range values {
			dest[i] = &values[i]
		}
		if err := rows.Scan(dest...); err != nil {
			_ = rows.Close()
			return "", fmt.Errorf("scan legacy memory row: %w", err)
		}
		record := make(map[string]interface{}, len(columns))
		for i, column := range columns {
			record[column] = values[i]
		}
		export.Rows = append(export.Rows, record)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return "", fmt.Errorf("iterate legacy memories: %w", err)
	}
	if err := rows.Close(); err != nil {
		return "", fmt.Errorf("close legacy memories: %w", err)
	}

	data, err := json.MarshalIndent(export, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encode legacy memory export: %w", err)
	}
	data = append(data, '\n')
	backupDir := filepath.Join(filepath.Dir(databasePath), "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return "", fmt.Errorf("create legacy memory backup directory: %w", err)
	}
	path := filepath.Join(backupDir, "memories-legacy-"+time.Now().UTC().Format("20060102T150405.000000000Z")+".json")
	tmp, err := os.CreateTemp(backupDir, ".memories-legacy-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create legacy memory export temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("secure legacy memory export: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("write legacy memory export: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("sync legacy memory export: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("close legacy memory export: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", fmt.Errorf("publish legacy memory export: %w", err)
	}
	return path, nil
}
