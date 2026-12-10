package inspect

import (
	"context"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// InspectionStore persists the latest workspace inspection in project memory.
type InspectionStore interface {
	PutInspection(context.Context, *project.Inspection) error
}
