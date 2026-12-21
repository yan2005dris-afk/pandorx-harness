package project

import (
	"context"
)

// ProfileReader reads the resolved profile of a project.
type ProfileReader interface {
	// ListStages returns the decision of every stage that has been
	// resolved, in wizard order.
	ListStages(ctx context.Context) ([]Decision, error)

	// GetState returns the project state, or nil when the project has
	// none.
	GetState(ctx context.Context) (*ProjectState, error)
}

// DecisionReader is optionally implemented by readers that can return all
// project memories, including decisions outside the onboarding profile.
type DecisionReader interface {
	ListDecisions(ctx context.Context) ([]Decision, error)
}
