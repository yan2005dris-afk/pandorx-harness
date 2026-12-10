package minimax

import (
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// materializedCapabilities holds the cleanup hook for MiniMax.
// MiniMax is an HTTP-only provider: it cannot write local configuration,
// so the materializer is a no-op that still acknowledges CapabilityRecords.
type materializedCapabilities struct {
	Cleanup func() error
}

// materializeCapabilities is a no-op for the MiniMax HTTP API provider.
// The provider receives CapabilityRecords via the request and can use them
// to enrich prompts, but cannot materialize them into native configuration.
func materializeCapabilities(_ string, records *run_flow.CapabilityRecords) (materializedCapabilities, error) {
	noop := func() error { return nil }
	if records == nil {
		return materializedCapabilities{Cleanup: noop}, nil
	}
	// MiniMax HTTP API does not support local config materialization.
	// CapabilityRecords are still accepted so the harness can pass profile
	// information for prompt enrichment.
	return materializedCapabilities{Cleanup: noop}, nil
}

// ErrNoLocalMaterialization is returned when a caller expects the MiniMax
// provider to write local configuration files.
var ErrNoLocalMaterialization = fmt.Errorf("minimax: HTTP API provider does not support local config materialization")
