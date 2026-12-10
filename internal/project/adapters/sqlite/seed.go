package sqlite

import (
	"context"
	"database/sql"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/knowledge"
)

// SeedKnowledge wraps knowledge.SeedBuiltinKnowledge to populate builtin topics into the knowledge DB.
func SeedKnowledge(ctx context.Context, db *sql.DB) error {
	return knowledge.SeedBuiltinKnowledge(ctx, db)
}
