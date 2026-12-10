package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestMaterializeCapabilities(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Skills: []governance.Skill{{ID: "review", Description: "Review carefully", Source: "catalog"}},
		MCPServers: []governance.MCPServer{{
			ID: "tools", Transport: governance.MCPTransportStdio,
			Command: []string{"mcp-tool", "--safe"}, EnvRefs: map[string]string{"TOKEN": "secret-ref"},
		}},
	})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	root := filepath.Join(workspace, ".pandorx", "materialized", "claude")
	skillDir := filepath.Join(root, "skills", "review")
	if want := []string{"--add-dir", skillDir, "--mcp-config", filepath.Join(root, "mcp.json")}; !equalStrings(got.Args, want) {
		t.Fatalf("args = %#v, want %#v", got.Args, want)
	}
	if len(got.Env) != 0 {
		t.Fatalf("env additions = %#v, want none", got.Env)
	}
	content, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		t.Fatalf("read skill: %v", err)
	}
	if !strings.Contains(string(content), "Review carefully") {
		t.Fatalf("skill content = %q", content)
	}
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
	if got := decoded.MCPServers["tools"]["env"].(map[string]any)["TOKEN"]; got != "${secret-ref}" {
		t.Fatalf("env ref = %#v, want ${secret-ref}", got)
	}
	if strings.Contains(string(config), "secret-value") {
		t.Fatal("config unexpectedly contains a secret value")
	}
}

func TestMaterializeCapabilitiesProfileless(t *testing.T) {
	got, err := materializeCapabilities(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(got.Args) != 0 || len(got.Env) != 0 {
		t.Fatalf("got %#v, want empty", got)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
