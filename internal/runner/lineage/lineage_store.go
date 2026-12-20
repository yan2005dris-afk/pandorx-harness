package lineage

import (
	"context"
)

// LineageStore is the persistence port for managing execution lineages and their step records.
type LineageStore interface {
	Save(ctx context.Context, lineage *Lineage) error
	Load(ctx context.Context, id string) (*Lineage, error)
	List(ctx context.Context) ([]string, error)
}
