package ollama

import (
	"os"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestMaterializeCapabilities_NilRecords(t *testing.T) {
	got, err := materializeCapabilities(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Args) != 0 {
		t.Errorf("expected no args, got %v", got.Args)
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestMaterializeCapabilities_SkillsOnly(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Skills: []governance.Skill{
			{ID: "review", Description: "Review carefully", Source: "catalog"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Args) != 2 {
		t.Fatalf("expected 2 args, got %d: %v", len(got.Args), got.Args)
	}
	if got.Args[0] != "--add-dir" {
		t.Errorf("args[0] = %q, want --add-dir", got.Args[0])
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestMaterializeCapabilities_MCPServers(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		MCPServers: []governance.MCPServer{
			{
				ID:        "pandorx",
				Transport: governance.MCPTransportStdio,
				Command:   []string{"pandorx", "mcp", "stdio"},
			},
		},
		ToolAllowlist: []string{"search_memory", "remember_project"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Args) != 2 {
		t.Fatalf("expected 2 args, got %d: %v", len(got.Args), got.Args)
	}
	if got.Args[0] != "--mcp-config" {
		t.Errorf("args[0] = %q, want --mcp-config", got.Args[0])
	}
	data, err := os.ReadFile(got.Args[1])
	if err != nil {
		t.Fatalf("read mcp config: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, `"pandorx"`) {
		t.Errorf("MCP config missing pandorx server: %s", content)
	}
	if !strings.Contains(content, `--tool-allowlist=search_memory,remember_project`) {
		t.Errorf("MCP config missing tool allowlist: %s", content)
	}
	info, err := os.Stat(got.Args[1])
	if err != nil {
		t.Fatal(err)
	}
	perm := info.Mode().Perm()
	if perm != 0o600 {
		t.Errorf("mcp config perm = %o, want 0600", perm)
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestProviderCapabilities(t *testing.T) {
	p := New()
	caps := p.ProviderCapabilities()
	if !caps.CapabilityRecords {
		t.Error("CapabilityRecords should be true")
	}
	if caps.LiveOutput {
		t.Error("LiveOutput should be false: Complete never writes req.LiveWriter")
	}
}
