package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/provider"
)

func TestMaterializeCarriesToolAllowlist(t *testing.T) {
	workspace := t.TempDir()
	_, err := materializeCapabilities(workspace, &provider.CapabilityRecords{
		Profile:       capabilities.AgentProfile{ID: "implementer", Version: "1.0.0", ToolAllowlist: []string{"search_memory", "remember_project"}},
		ToolAllowlist: []string{"search_memory", "remember_project"},
		MCPServers: []capabilities.MCPServer{{
			ID: "pandorx", Transport: capabilities.MCPTransportStdio,
			Command: []string{"pandorx", "mcp", "stdio"},
		}},
	})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	root := filepath.Join(workspace, ".pandorx", "materialized", "claude")
	config, err := os.ReadFile(filepath.Join(root, "mcp.json"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var decoded struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(config, &decoded); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	entry := decoded.MCPServers["pandorx"]
	args, _ := entry["args"].([]any)
	found := false
	for _, arg := range args {
		if s, ok := arg.(string); ok && s == "--tool-allowlist=search_memory,remember_project" {
			found = true
		}
	}
	if !found {
		t.Fatalf("materialized pandorx args = %v, want --tool-allowlist flag", args)
	}
	if strings.Contains(string(config), "delegate") {
		t.Fatalf("materialized config must not carry delegate tool: %s", config)
	}
}
