package tui

import (
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestSplitModelEffort(t *testing.T) {
	tests := []struct {
		id         string
		wantBase   string
		wantEffort string
		wantHas    bool
	}{
		{"gemini-4-argon-medium", "gemini-4-argon", "medium", true},
		{"gemini-4-argon-high", "gemini-4-argon", "high", true},
		{"gemini-4-argon-low", "gemini-4-argon", "low", true},
		{"gemini-4-neon-xhigh", "gemini-4-neon", "xhigh", true},
		{"claude-opus-4-8", "claude-opus-4-8", "", false},
		{"junie/grok-4.5", "junie/grok-4.5", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			base, effort, has := splitModelEffort(tt.id)
			if base != tt.wantBase || effort != tt.wantEffort || has != tt.wantHas {
				t.Fatalf("splitModelEffort(%q) = (%q, %q, %v); want (%q, %q, %v)",
					tt.id, base, effort, has, tt.wantBase, tt.wantEffort, tt.wantHas)
			}
		})
	}
}

func TestGroupModelEntries(t *testing.T) {
	entries := []governance.ModelCatalogEntry{
		{ID: "claude-sonnet-5", DisplayName: "Claude Sonnet 5"},
		{ID: "gemini-4-neon-high", DisplayName: "Gemini 4 Neon (High)"},
		{ID: "gemini-4-neon-xhigh", DisplayName: "Gemini 4 Neon (XHigh)"},
		{ID: "gemini-4-neon-medium", DisplayName: "Gemini 4 Neon (Medium)"},
		{ID: "gemini-4-neon-low", DisplayName: "Gemini 4 Neon (Low)"},
		{ID: "junie/grok-4.7", DisplayName: "Grok 4.7"},
	}

	grouped := groupModelEntries(entries)

	if len(grouped) != 3 {
		t.Fatalf("expected 3 grouped models, got %d", len(grouped))
	}

	if grouped[0].BaseID != "claude-sonnet-5" || grouped[0].HasEfforts() {
		t.Errorf("unexpected first item: %+v", grouped[0])
	}

	neon := grouped[1]
	if neon.BaseID != "gemini-4-neon" {
		t.Errorf("expected base ID gemini-4-neon, got %s", neon.BaseID)
	}
	if !neon.HasEfforts() || len(neon.Efforts) != 4 {
		t.Errorf("expected 4 efforts for neon, got %d", len(neon.Efforts))
	}
	if neon.DisplayName != "Gemini 4 Neon" {
		t.Errorf("expected cleaned display name 'Gemini 4 Neon', got %q", neon.DisplayName)
	}

	if grouped[2].BaseID != "junie/grok-4.7" {
		t.Errorf("expected third item junie/grok-4.7, got %s", grouped[2].BaseID)
	}
}
