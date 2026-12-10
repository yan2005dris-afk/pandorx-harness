package run_flow_test

import (
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestSelectCapabilityRecordsCarriesToolAllowlist(t *testing.T) {
	profile := governance.AgentProfile{
		ID:            "implementer",
		Version:       "1.0.0",
		MCPServerIDs:  []string{"pandorx"},
		ToolAllowlist: []string{"search_memory", "remember_project"},
	}
	records := run_flow.SelectCapabilityRecords(profile, nil, []governance.MCPServer{
		{ID: "pandorx", Version: "0.1.0", Transport: governance.MCPTransportStdio, Command: []string{"pandorx", "mcp", "stdio"}},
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
