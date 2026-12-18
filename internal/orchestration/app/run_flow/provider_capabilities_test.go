package run_flow_test

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/antigravity"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/claude"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/codex"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/devin"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/gemini"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/junie"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/mcode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/minimax"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/ollama"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/providers/opencode"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestProviderCapabilities(t *testing.T) {
	tests := []struct {
		name     string
		provider run_flow.Provider
		want     run_flow.ProviderCapabilitySet
	}{
		{name: "claude", provider: claude.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true}},
		{name: "opencode", provider: opencode.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true}},
		{name: "junie", provider: junie.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true}},
		{name: "antigravity", provider: antigravity.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, CapabilityRecords: true}},
		{name: "codex", provider: codex.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true}},
		{name: "devin", provider: devin.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true}},
		{name: "mcode", provider: mcode.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, SessionContinuity: true, CapabilityRecords: true}},
		{name: "minimax api", provider: minimax.NewProvider(""), want: run_flow.ProviderCapabilitySet{CapabilityRecords: true}},
		{name: "gemini api", provider: gemini.New(gemini.NewHTTPAPIStrategy("")), want: run_flow.ProviderCapabilitySet{CapabilityRecords: true}},
		{name: "ollama", provider: ollama.New(), want: run_flow.ProviderCapabilitySet{LiveOutput: true, CapabilityRecords: true}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := run_flow.CapabilitiesOf(tt.provider); got != tt.want {
				t.Errorf("CapabilitiesOf() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
