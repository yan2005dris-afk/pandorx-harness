package tui

import (
	"strings"
	"testing"
)

func TestMCPServersViewRendersHelpfulEmptyState(t *testing.T) {
	m := New(nil)
	m.Screen = ScreenMCPServers
	m.MCPServers.Loaded = true
	m.MCPServers.Servers = nil

	view := m.View()
	for _, want := range []string{
		"No hay servidores MCP registrados",
		"dbhub",
		"codegraph",
		"context7",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("empty ScreenMCPServers view missing %q:\n%s", want, view)
		}
	}
}

func TestMergeRecommendedMCPServersExposesSelectableDefaults(t *testing.T) {
	merged := mergeRecommendedMCPServers(nil)
	ids := map[string]bool{}
	for _, s := range merged {
		ids[s.ID] = true
	}
	for _, want := range []string{"context7", "codegraph", "dbhub"} {
		if !ids[want] {
			t.Errorf("expected recommended server %q in merged list, got %+v", want, merged)
		}
	}
	if ids["engram"] || ids["codebase-memory"] || ids["pandorx"] {
		t.Errorf("unexpected retired server in recommended list: %+v", merged)
	}
}
