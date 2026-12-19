package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

var _ sdomain.ArtifactReferenceIndex = (*ArtifactReferenceIndexSQLite)(nil)

// ArtifactReferenceIndexSQLite indexes the artifact references persisted in a
// workspace database. It walks the JSON payloads, so it sees every reference
// field (output, baseline, package and any future one) without a schema.
type ArtifactReferenceIndexSQLite struct {
	db *platsqlite.DB
}

// NewArtifactReferenceIndexSQLite returns the index of one workspace database.
func NewArtifactReferenceIndexSQLite(db *platsqlite.DB) *ArtifactReferenceIndexSQLite {
	return &ArtifactReferenceIndexSQLite{db: db}
}

// artifactReferenceRows reads both places a lineage persists its steps.
const artifactReferenceRows = `
SELECT 'lineages/' || id, payload FROM lineages
UNION ALL
SELECT 'step_records/' || step_id, payload FROM step_records`

// References returns every persisted reference keyed by content hash. One
// statement is one snapshot: a concurrent save is seen whole or not at all.
func (i *ArtifactReferenceIndexSQLite) References(ctx context.Context) (map[string][]sdomain.ArtifactReference, error) {
	if i == nil || i.db == nil {
		return nil, fmt.Errorf("artifact references: sqlite db is nil")
	}
	rows, err := i.db.QueryContext(ctx, artifactReferenceRows)
	if err != nil {
		return nil, fmt.Errorf("artifact references: query payloads: %w", err)
	}
	defer rows.Close()
	references := make(map[string][]sdomain.ArtifactReference)
	for rows.Next() {
		var source, payload string
		if err := rows.Scan(&source, &payload); err != nil {
			return nil, fmt.Errorf("artifact references: scan payload: %w", err)
		}
		var value any
		if err := json.Unmarshal([]byte(payload), &value); err != nil {
			return nil, fmt.Errorf("artifact references: decode %s: %w", source, err)
		}
		collectArtifactReferences(value, source, references)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("artifact references: read payloads: %w", err)
	}
	return references, nil
}

// collectArtifactReferences walks decoded JSON and records every object that
// is a v1 artifact reference; the path names where it was found.
func collectArtifactReferences(value any, source string, out map[string][]sdomain.ArtifactReference) {
	switch node := value.(type) {
	case map[string]any:
		if ref, ok := artifactReferenceAt(node, source); ok {
			out[ref.Hash] = append(out[ref.Hash], ref)
			return
		}
		for key, child := range node {
			collectArtifactReferences(child, source+"."+key, out)
		}
	case []any:
		for index, child := range node {
			collectArtifactReferences(child, fmt.Sprintf("%s[%d]", source, index), out)
		}
	}
}

// artifactReferenceAt recognizes a well-formed v1 reference. A partial or
// foreign object is not a reference and is not protected.
func artifactReferenceAt(node map[string]any, source string) (sdomain.ArtifactReference, bool) {
	schema, _ := node["schema"].(string)
	owner, _ := node["owner"].(string)
	hash, _ := node["hash"].(string)
	if schema != sdomain.ArtifactRefSchemaV1 || sdomain.ValidateArtifactOwner(owner) != nil ||
		!strings.HasPrefix(hash, sdomain.ArtifactHashPrefix) || len(hash) != len(sdomain.ArtifactHashPrefix)+64 {
		return sdomain.ArtifactReference{}, false
	}
	return sdomain.ArtifactReference{Owner: owner, Hash: hash, Source: source}, true
}
