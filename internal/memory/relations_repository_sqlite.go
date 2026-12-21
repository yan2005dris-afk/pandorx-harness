package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/project"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// RelationRepositorySQLite keeps each relation in the database owned by its
// source record. Project records can point at global knowledge, but global
// knowledge never stores or discovers project-owned edges.
type RelationRepositorySQLite struct {
	projectDB   *sqlite.DB
	knowledgeDB *sqlite.DB
}

var _ RelationsRepository = (*RelationRepositorySQLite)(nil)

func NewRelationRepositorySQLite(projectDB, knowledgeDB *sqlite.DB) *RelationRepositorySQLite {
	return &RelationRepositorySQLite{projectDB: projectDB, knowledgeDB: knowledgeDB}
}

func (r *RelationRepositorySQLite) ReplacePDDIndex(ctx context.Context, records []RecordSummary) error {
	if r == nil || r.projectDB == nil {
		return fmt.Errorf("relation repository sqlite: project database is not open")
	}
	if err := ValidatePDDIndex(records); err != nil {
		return err
	}
	return r.projectDB.WithTx(ctx, func(tx *sql.Tx) error {
		desired := make(map[string]struct{}, len(records))
		for _, record := range records {
			desired[record.Reference.Key()] = struct{}{}
		}
		rows, err := tx.QueryContext(ctx, "SELECT kind, id FROM project_record_index")
		if err != nil {
			return err
		}
		var stale []struct{ kind, id string }
		for rows.Next() {
			var kind, id string
			if err := rows.Scan(&kind, &id); err != nil {
				_ = rows.Close()
				return err
			}
			key := Reference{Scope: ScopeProject, Kind: Kind(kind), ID: id}.Key()
			if _, ok := desired[key]; !ok {
				stale = append(stale, struct{ kind, id string }{kind, id})
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, item := range stale {
			if _, err := tx.ExecContext(ctx, "DELETE FROM project_record_index WHERE kind=? AND id=?", item.kind, item.id); err != nil {
				return err
			}
		}
		for _, record := range records {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO project_record_index (kind, id, title, path, status, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(kind, id) DO UPDATE SET
    title = excluded.title,
    path = excluded.path,
    status = excluded.status,
    updated_at = excluded.updated_at
WHERE project_record_index.title != excluded.title
   OR project_record_index.path != excluded.path
   OR project_record_index.status != excluded.status;`, string(record.Reference.Kind), record.Reference.ID, record.Title, record.Path, record.Status, time.Now().UTC()); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *RelationRepositorySQLite) Resolve(ctx context.Context, ref Reference) (RecordSummary, bool, error) {
	if err := ref.Validate(); err != nil {
		return RecordSummary{}, false, err
	}
	if ref.Scope == ScopeExternal {
		return RecordSummary{Reference: ref, Title: ref.ID, Status: "unresolved"}, false, nil
	}
	db, err := r.database(ref.Scope)
	if err != nil {
		return RecordSummary{}, false, err
	}
	var record RecordSummary
	record.Reference = ref
	switch ref.Scope {
	case ScopeProject:
		switch ref.Kind {
		case KindPDDFeature, KindPDDTask, KindPDDSpec, KindPDDWorkItem, KindPDDPlan, KindPDDApply, KindPDDReview:
			err = db.QueryRowContext(ctx, `SELECT title, path, status FROM project_record_index WHERE kind = ? AND id = ?`, string(ref.Kind), ref.ID).Scan(&record.Title, &record.Path, &record.Status)
		case KindDecision:
			err = db.QueryRowContext(ctx, `SELECT title FROM project_decisions WHERE id = ?`, ref.ID).Scan(&record.Title)
			record.Status = "recorded"
		case KindWorkLog:
			var payload string
			err = db.QueryRowContext(ctx, `SELECT payload FROM project_work_log WHERE id = ?`, ref.ID).Scan(&payload)
			if err == nil {
				var entry project.WorkLogEntry
				if decodeErr := json.Unmarshal([]byte(payload), &entry); decodeErr != nil {
					return RecordSummary{}, false, fmt.Errorf("decode work log %q: %w", ref.ID, decodeErr)
				}
				record.Title, record.Status = entry.Title, string(entry.Status)
			}
		case KindLineage:
			err = db.QueryRowContext(ctx, `SELECT flow_name, status FROM lineages WHERE id = ?`, ref.ID).Scan(&record.Title, &record.Status)
		case KindReceipt:
			err = db.QueryRowContext(ctx, `SELECT schema, terminal_state FROM receipts WHERE lineage_id = ?`, ref.ID).Scan(&record.Title, &record.Status)
		default:
			return RecordSummary{}, false, fmt.Errorf("unsupported project record kind %q", ref.Kind)
		}
	case ScopeKnowledge:
		err = db.QueryRowContext(ctx, `SELECT title, kind FROM knowledge_items WHERE id = ?`, ref.ID).Scan(&record.Title, &record.Status)
		if errors.Is(err, sql.ErrNoRows) && !strings.HasPrefix(ref.ID, "gotcha:") && !strings.HasPrefix(ref.ID, "doc:") {
			norm := NormalizeKnowledgeQuery(ref.ID)
			err = db.QueryRowContext(ctx, `SELECT title, kind FROM knowledge_items WHERE id IN (?, ?, ?) LIMIT 1`, "gotcha:"+ref.ID, "gotcha:"+norm, "doc:"+ref.ID).Scan(&record.Title, &record.Status)
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return RecordSummary{}, false, nil
	}
	if err != nil {
		return RecordSummary{}, false, fmt.Errorf("resolve %s: %w", ref.Key(), err)
	}
	return record, true, nil
}

func (r *RelationRepositorySQLite) PutRelation(ctx context.Context, relation Relation) error {
	if r == nil {
		return fmt.Errorf("relation repository sqlite: repository is nil")
	}
	relation = relation.Normalize()
	if err := relation.Validate(); err != nil {
		return err
	}
	db, err := r.database(relation.Source.Scope)
	if err != nil {
		return err
	}
	table := "project_relations"
	if relation.Source.Scope == ScopeKnowledge {
		table = "knowledge_relations"
	}
	query := fmt.Sprintf(`
INSERT OR IGNORE INTO %s (
    source_kind, source_id, relation_type,
    target_scope, target_kind, target_id, provenance, evidence, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);`, table)
	_, err = db.ExecContext(ctx, query,
		string(relation.Source.Kind), relation.Source.ID, string(relation.Type),
		string(relation.Target.Scope), string(relation.Target.Kind), relation.Target.ID,
		string(relation.Provenance), relation.Evidence, time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("persist relation: %w", err)
	}
	return nil
}

func (r *RelationRepositorySQLite) FindRelations(ctx context.Context, ref Reference, direction Direction, limit int) ([]Relation, error) {
	if err := ref.Validate(); err != nil {
		return nil, err
	}
	if !direction.Valid() {
		return nil, fmt.Errorf("invalid relation direction %q", direction)
	}
	if limit <= 0 || limit > MaxRelatedRecords {
		limit = MaxRelatedRecords
	}
	databases := []struct {
		db    *sqlite.DB
		table string
		scope Scope
	}{}
	if ref.Scope == ScopeProject || ref.Scope == ScopeKnowledge || ref.Scope == ScopeExternal {
		if r != nil && r.projectDB != nil {
			databases = append(databases, struct {
				db    *sqlite.DB
				table string
				scope Scope
			}{r.projectDB, "project_relations", ScopeProject})
		}
	}
	if ref.Scope == ScopeKnowledge || ref.Scope == ScopeExternal {
		if r != nil && r.knowledgeDB != nil {
			databases = append(databases, struct {
				db    *sqlite.DB
				table string
				scope Scope
			}{r.knowledgeDB, "knowledge_relations", ScopeKnowledge})
		}
	}
	var result []Relation
	for _, source := range databases {
		remaining := limit - len(result)
		if remaining <= 0 {
			break
		}
		items, err := findRelationsInDB(ctx, source.db, source.table, source.scope, ref, direction, remaining)
		if err != nil {
			return nil, err
		}
		result = append(result, items...)
	}
	return result, nil
}

func findRelationsInDB(ctx context.Context, db *sqlite.DB, table string, owner Scope, ref Reference, direction Direction, limit int) ([]Relation, error) {
	wantOutgoing := direction == DirectionOutgoing || direction == DirectionBoth
	wantIncoming := direction == DirectionIncoming || direction == DirectionBoth
	query := fmt.Sprintf(`SELECT source_kind, source_id, relation_type, target_scope, target_kind, target_id, provenance, evidence
FROM %s
WHERE ((? = 1 AND source_kind = ? AND source_id = ?) OR
       (? = 1 AND target_scope = ? AND target_kind = ? AND target_id = ?))
ORDER BY created_at, source_kind, source_id, relation_type, target_id
LIMIT ?`, table)
	rows, err := db.QueryContext(ctx, query,
		boolInt(wantOutgoing), string(ref.Kind), ref.ID,
		boolInt(wantIncoming), string(ref.Scope), string(ref.Kind), ref.ID,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query %s: %w", table, err)
	}
	defer rows.Close()
	var result []Relation
	for rows.Next() {
		var sourceKind, sourceID, relationType, targetScope, targetKind, targetID, provenance, evidence string
		if err := rows.Scan(&sourceKind, &sourceID, &relationType, &targetScope, &targetKind, &targetID, &provenance, &evidence); err != nil {
			return nil, err
		}
		result = append(result, Relation{
			Source:     Reference{Scope: owner, Kind: Kind(sourceKind), ID: sourceID},
			Type:       RelationType(relationType),
			Target:     Reference{Scope: Scope(targetScope), Kind: Kind(targetKind), ID: targetID},
			Provenance: RelationsProvenance(provenance), Evidence: evidence,
		})
	}
	return result, rows.Err()
}

// findKnowledgeRelations loads the same ordered relation list as FindRelations
// for a group of candidates, using only the global knowledge database.
func (r *RelationRepositorySQLite) findKnowledgeRelations(ctx context.Context, refs []Reference) (map[Reference][]Relation, error) {
	result := make(map[Reference][]Relation, len(refs))
	const chunkSize = 500
	for offset := 0; offset < len(refs); offset += chunkSize {
		chunk := refs[offset:min(offset+chunkSize, len(refs))]
		if err := r.loadKnowledgeRelationChunk(ctx, chunk, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (r *RelationRepositorySQLite) loadKnowledgeRelationChunk(ctx context.Context, refs []Reference, result map[Reference][]Relation) error {
	values := strings.Repeat("(?),", len(refs)-1) + "(?)"
	args := make([]any, len(refs))
	inChunk := make(map[Reference]bool, len(refs))
	for i, ref := range refs {
		args[i] = ref.ID
		inChunk[ref] = true
	}
	query := `WITH candidate(id) AS (VALUES ` + values + `)
SELECT source_kind, source_id, relation_type, target_scope, target_kind, target_id, provenance, evidence
FROM knowledge_relations
WHERE (source_kind = 'knowledge_item' AND source_id IN (SELECT id FROM candidate))
   OR (target_scope = 'knowledge' AND target_kind = 'knowledge_item' AND target_id IN (SELECT id FROM candidate))
ORDER BY created_at, source_kind, source_id, relation_type, target_id`
	rows, err := r.knowledgeDB.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		edge := Relation{Source: Reference{Scope: ScopeKnowledge}}
		if err := rows.Scan(&edge.Source.Kind, &edge.Source.ID, &edge.Type, &edge.Target.Scope,
			&edge.Target.Kind, &edge.Target.ID, &edge.Provenance, &edge.Evidence); err != nil {
			return err
		}
		if inChunk[edge.Source] && len(result[edge.Source]) < MaxRelatedRecords {
			result[edge.Source] = append(result[edge.Source], edge)
		}
		if edge.Source != edge.Target && inChunk[edge.Target] && len(result[edge.Target]) < MaxRelatedRecords {
			result[edge.Target] = append(result[edge.Target], edge)
		}
	}
	return rows.Err()
}

func (r *RelationRepositorySQLite) database(scope Scope) (*sqlite.DB, error) {
	if r == nil {
		return nil, fmt.Errorf("relation repository sqlite: repository is nil")
	}
	switch scope {
	case ScopeProject:
		if r.projectDB == nil {
			return nil, fmt.Errorf("relation repository sqlite: project database is not open")
		}
		return r.projectDB, nil
	case ScopeKnowledge:
		if r.knowledgeDB == nil {
			return nil, fmt.Errorf("relation repository sqlite: knowledge database is not open")
		}
		return r.knowledgeDB, nil
	default:
		return nil, fmt.Errorf("relation repository sqlite: scope %q has no owning database", scope)
	}
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
