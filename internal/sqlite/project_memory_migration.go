package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const memoryLifecycleMigrationVersion = 2

type migratedProjectMemory struct {
	id       string
	category string
	title    string
	payload  string
}

// projectMemoryReviewSnapshot gives a human enough context to reclassify an
// ambiguous legacy pattern without having to infer it from its title alone.
type projectMemoryReviewSnapshot struct {
	ID                  string   `json:"id"`
	Title               string   `json:"title"`
	Content             string   `json:"content,omitempty"`
	Source              string   `json:"source,omitempty"`
	Evidence            []string `json:"evidence,omitempty"`
	OriginalCategory    string   `json:"original_category"`
	ProvisionalCategory string   `json:"provisional_category"`
	MigrationVersion    int      `json:"migration_version"`
}

func (db *DB) memoryReviewSnapshotPath(version int) string {
	return filepath.Join(filepath.Dir(db.path), "backups", fmt.Sprintf("migration-%d-review.json", version))
}

func (db *DB) writeMemoryMigrationSnapshot(version int, entries []projectMemoryReviewSnapshot) error {
	if db.path == "" || db.path == ":memory:" {
		return nil
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return fmt.Errorf("encode review snapshot: %w", err)
	}
	data = append(data, '\n')
	path := db.memoryReviewSnapshotPath(version)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create review snapshot directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".memory-review-*.tmp")
	if err != nil {
		return fmt.Errorf("create review snapshot temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("secure review snapshot: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write review snapshot: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync review snapshot: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close review snapshot: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("publish review snapshot: %w", err)
	}
	return nil
}

func migrateProjectMemoryLifecycleTx(ctx context.Context, tx *sql.Tx) ([]projectMemoryReviewSnapshot, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, category, title, payload FROM project_decisions ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("read project memories: %w", err)
	}
	var records []migratedProjectMemory
	for rows.Next() {
		var record migratedProjectMemory
		if err := rows.Scan(&record.id, &record.category, &record.title, &record.payload); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan project memory: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("iterate project memories: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close project memory rows: %w", err)
	}

	var snapshot []projectMemoryReviewSnapshot
	for _, record := range records {
		var payload map[string]any
		if err := json.Unmarshal([]byte(record.payload), &payload); err != nil {
			return nil, fmt.Errorf("decode project memory %q: %w", record.id, err)
		}
		category := strings.TrimSpace(record.category)
		if value, ok := payload["category"].(string); ok && value != "" {
			category = value
		}
		if category == "pattern" {
			payload["original_category"] = "pattern"
			payload["migration_version"] = memoryLifecycleMigrationVersion
			payload["needs_review"] = true
			payload["category"] = "convention"
			if payload["state"] == nil || payload["state"] == "" {
				payload["state"] = "approved"
			}
			if payload["provenance"] == nil || payload["provenance"] == "" {
				payload["provenance"] = migrationMemoryProvenance(payload)
			}
			content, _ := payload["content"].(string)
			source, _ := payload["source"].(string)
			evidence := migrationEvidence(payload["evidence"])
			snapshot = append(snapshot, projectMemoryReviewSnapshot{
				ID: record.id, Title: record.title, Content: content, Source: source, Evidence: evidence,
				OriginalCategory: "pattern", ProvisionalCategory: "convention",
				MigrationVersion: memoryLifecycleMigrationVersion,
			})
		} else {
			payload["category"] = category
			if payload["state"] == nil || payload["state"] == "" {
				payload["state"] = "approved"
			}
			if payload["provenance"] == nil || payload["provenance"] == "" {
				payload["provenance"] = migrationMemoryProvenance(payload)
			}
		}
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode project memory %q: %w", record.id, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE project_decisions SET category = ?, payload = ? WHERE id = ?`, payload["category"], string(encoded), record.id); err != nil {
			return nil, fmt.Errorf("migrate project memory %q: %w", record.id, err)
		}
	}
	return snapshot, nil
}

func migrationMemoryProvenance(payload map[string]any) string {
	switch payload["source"] {
	case "user", "confirmed":
		return "human_confirmed"
	default:
		return "repository_evidence"
	}
}

func migrationEvidence(raw any) []string {
	values, ok := raw.([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if s, ok := value.(string); ok && s != "" {
			result = append(result, s)
		}
	}
	return result
}

func (db *DB) ensureMemoryMigrationSnapshot(ctx context.Context, version int) error {
	if db.path == "" || db.path == ":memory:" {
		return nil
	}
	path := db.memoryReviewSnapshotPath(version)
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect review snapshot: %w", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT id, title, payload FROM project_decisions WHERE json_extract(payload, '$.needs_review') = 1 AND json_extract(payload, '$.migration_version') = ? ORDER BY id ASC`, version)
	if err != nil {
		return fmt.Errorf("query migrated memories for review snapshot: %w", err)
	}
	var entries []projectMemoryReviewSnapshot
	for rows.Next() {
		var id, title, raw string
		if err := rows.Scan(&id, &title, &raw); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan migrated memory: %w", err)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			_ = rows.Close()
			return fmt.Errorf("decode migrated memory %q: %w", id, err)
		}
		content, _ := payload["content"].(string)
		source, _ := payload["source"].(string)
		evidence := migrationEvidence(payload["evidence"])
		original, _ := payload["original_category"].(string)
		category, _ := payload["category"].(string)
		migrationVersion, _ := payload["migration_version"].(float64)
		entries = append(entries, projectMemoryReviewSnapshot{
			ID: id, Title: title, Content: content, Source: source, Evidence: evidence,
			OriginalCategory: original, ProvisionalCategory: category,
			MigrationVersion: int(migrationVersion),
		})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("iterate migrated memories: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close migrated memory rows: %w", err)
	}
	return db.writeMemoryMigrationSnapshot(version, entries)
}
