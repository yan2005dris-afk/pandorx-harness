package runner_test

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/runner"
)

func TestSelectCapabilityRecordsCarriesToolAllowlist(t *testing.T) {
	profile := capabilities.AgentProfile{
		ID:            "implementer",
		Version:       "1.0.0",
		MCPServerIDs:  []string{"pandorx"},
		ToolAllowlist: []string{"search_memory", "remember_project"},
	}
	records := runner.SelectCapabilityRecords(profile, nil, []capabilities.MCPServer{
		{ID: "pandorx", Version: "0.1.0", Transport: capabilities.MCPTransportStdio, Command: []string{"pandorx", "mcp", "stdio"}},
	})
	want := []string{"search_memory", "remember_project"}
	if len(records.ToolAllowlist) != len(want) {
		t.Fatalf("records allowlist = %v, want %v", records.ToolAllowlist, want)
	}
	for i := range want {
		if records.ToolAllowlist[i] != want[i] {
			t.Fatalf("records allowlist = %v, want %v", records.ToolAllowlist, want)
		}
	}
}
