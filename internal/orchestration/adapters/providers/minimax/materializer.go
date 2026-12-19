package minimax

import (
	"fmt"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// materializedCapabilities holds the cleanup hook for MiniMax.
// MiniMax is an HTTP-only provider: it cannot write local configuration,
// so the materializer is a no-op. The adapter therefore does not declare
// CapabilityRecords (ADR 0044 D6): accepting records is not materializing them.
type materializedCapabilities struct {
	Cleanup func() error
}

// materializeCapabilities is a no-op for the MiniMax HTTP API provider.
// It never turns records into provider-readable configuration, so a nil
// error does not mean the adapter supports them.
func materializeCapabilities(_ string, records *run_flow.CapabilityRecords) (materializedCapabilities, error) {
	noop := func() error { return nil }
	if records == nil {
		return materializedCapabilities{Cleanup: noop}, nil
	}
	return materializedCapabilities{Cleanup: noop}, nil
}

// ErrNoLocalMaterialization is returned when a caller expects the MiniMax
// provider to write local configuration files.
var ErrNoLocalMaterialization = fmt.Errorf("minimax: HTTP API provider does not support local config materialization")
