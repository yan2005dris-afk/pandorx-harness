// Package profiles selects the domain profiles that apply to a workspace.
package profiles

import (
	"context"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// Catalog is the port the selection use case consumes: the set of known,
// already validated profiles, ordered by name.
type Catalog interface {
	List(ctx context.Context) ([]orchestration.Profile, error)
}
