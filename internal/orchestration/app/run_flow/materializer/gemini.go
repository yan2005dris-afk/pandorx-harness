package materializer

import (
	"context"
	"fmt"
)

const geminiProviderName = "gemini"

// GeminiMaterializer is a no-op materializer since Gemini is an HTTP-only
// provider. It cannot write local configuration, so it returns an empty result.
type GeminiMaterializer struct{}

// Ensure compile-time satisfaction of ProviderMaterializer.
var _ ProviderMaterializer = (*GeminiMaterializer)(nil)

// Provider returns the stable provider identifier.
func (m *GeminiMaterializer) Provider() string {
	return geminiProviderName
}

// Materialize is a no-op for the Gemini HTTP API provider.
// The provider receives CapabilityRecords via the request and can use them
// to enrich prompts, but cannot materialize them into native configuration.
func (m *GeminiMaterializer) Materialize(_ context.Context, _ MaterializeRequest) (MaterializeResult, error) {
	noop := func() error { return nil }
	return MaterializeResult{Cleanup: noop}, nil
}

// ErrNoLocalMaterialization is returned when a caller expects the Gemini
// provider to write local configuration files.
var ErrNoLocalMaterialization = fmt.Errorf("gemini: HTTP API provider does not support local config materialization")
