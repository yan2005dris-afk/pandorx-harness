package project

import (
	"context"
)

// InspectionStore persists the latest workspace inspection in project memory.
type InspectionStore interface {
	PutInspection(context.Context, *Inspection) error
}
