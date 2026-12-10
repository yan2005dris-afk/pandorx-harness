package opencode

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestMaterializeCarriesToolAllowlist(t *testing.T) {
	workspace := t.TempDir()
	restore := setPersonaConfigPath(filepath.Join(t.TempDir(), "missing-opencode.json"))
	defer restore()

	mat, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Profile:       governance.AgentProfile{ID: "implementer", Version: "1.0.0", ToolAllowlist: []string{"search_memory", "remember_project"}},
		ToolAllowlist: []string{"search_memory", "remember_project"},
		MCPServers: []governance.MCPServer{{
			ID: "pandorx", Version: "0.1.0", Transport: governance.MCPTransportStdio,
			Command: []string{"pandorx", "mcp", "stdio"},
		}},
	})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	defer mat.Cleanup()

	raw, err := os.ReadFile(filepath.Join(mat.Dir, "opencode", "opencode.json"))
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	mcpBlock, _ := decoded["mcp"].(map[string]any)
	entry, _ := mcpBlock["pandorx"].(map[string]any)
	cmd, _ := entry["command"].([]any)
	found := false
	for _, item := range cmd {
		if s, ok := item.(string); ok && s == "--tool-allowlist=search_memory,remember_project" {
			found = true
		}
	}
	if !found {
		t.Fatalf("materialized pandorx command = %v, want --tool-allowlist flag", cmd)
	}
	if strings.Contains(string(raw), "delegate") {
		t.Fatalf("materialized config must not carry delegate tool: %s", raw)
	}
}
