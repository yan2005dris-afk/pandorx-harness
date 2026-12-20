package runner

import (
	"context"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// Catalog is the port the selection use case consumes: the set of known,
// already validated profiles, ordered by name.
type Catalog interface {
	List(ctx context.Context) ([]orchestration.Profile, error)
}
