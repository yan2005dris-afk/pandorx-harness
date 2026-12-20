package knowledge

import (
	"context"
	"database/sql"
)

// SeedKnowledge wraps knowledge.SeedBuiltinKnowledge to populate builtin topics into the knowledge DB.
func SeedKnowledge(ctx context.Context, db *sql.DB) error {
	return SeedBuiltinKnowledge(ctx, db)
}
