package materializer

import (
	"context"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// ProviderMaterializer is the strategy interface for materializing provider-specific
// capability configurations. Each provider (claude, junie, gemini, etc.) has a
// dedicated materializer that writes its native configuration format.
type ProviderMaterializer interface {
	// Provider returns the stable provider identifier (e.g., "claude", "junie").
	Provider() string

	// Materialize writes the capability records into provider-specific configuration
	// files and returns any CLI arguments needed to reference them.
	Materialize(ctx context.Context, req MaterializeRequest) (MaterializeResult, error)
}

// MaterializeRequest is the input to a ProviderMaterializer.
type MaterializeRequest struct {
	// Workspace is the workspace root directory.
	Workspace string
	// Role is the role name (e.g., "implementer", "reviewer").
	Role string
	// Records are the capability records to materialize.
	Records *run_flow.CapabilityRecords
}

// MaterializeResult holds the output of a successful materialization.
type MaterializeResult struct {
	// Args are the CLI arguments to pass to the provider.
	Args []string
	// Cleanup is an optional function to clean up ephemeral files.
	Cleanup func() error
}
