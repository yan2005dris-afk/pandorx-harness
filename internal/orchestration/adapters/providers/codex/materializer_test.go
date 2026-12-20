package codex

import (
	"os"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/config"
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

func TestMaterializeCapabilities_MCPServers(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		MCPServers: []config.MCPServer{
			{
				ID:        "pandorx",
				Transport: config.MCPTransportStdio,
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
	if got.Args[0] != "--config" {
		t.Errorf("args[0] = %q, want --config", got.Args[0])
	}
	// Verify config.toml content
	data, err := os.ReadFile(got.Args[1])
	if err != nil {
		t.Fatalf("read config.toml: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, `[mcp_servers.pandorx]`) {
		t.Errorf("config.toml missing pandorx server: %s", content)
	}
	if !strings.Contains(content, `--tool-allowlist=search_memory,remember_project`) {
		t.Errorf("config.toml missing tool allowlist: %s", content)
	}
	// Verify permissions
	info, err := os.Stat(got.Args[1])
	if err != nil {
		t.Fatal(err)
	}
	perm := info.Mode().Perm()
	if perm != 0o600 {
		t.Errorf("config.toml perm = %o, want 0600", perm)
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestMaterializeCapabilities_Skills(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Skills: []config.Skill{
			{ID: "review", Description: "Review carefully", Source: "catalog"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Skills are written alongside config.toml
	if len(got.Args) != 2 {
		t.Fatalf("expected 2 args, got %d: %v", len(got.Args), got.Args)
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestMaterializeCapabilities_DirectoryPermissions(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		MCPServers: []config.MCPServer{
			{
				ID:        "test-server",
				Transport: config.MCPTransportStdio,
				Command:   []string{"test"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Find the run directory
	configPath := got.Args[1]
	runDir := configPath[:strings.LastIndex(configPath, "/")]
	info, err := os.Stat(runDir)
	if err != nil {
		t.Fatal(err)
	}
	perm := info.Mode().Perm()
	if perm != 0o700 {
		t.Errorf("run dir perm = %o, want 0700", perm)
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestRenderConfigTOML(t *testing.T) {
	records := &run_flow.CapabilityRecords{
		MCPServers: []config.MCPServer{
			{
				ID:        "pandorx",
				Transport: config.MCPTransportStdio,
				Command:   []string{"pandorx", "mcp", "stdio"},
			},
			{
				ID:        "remote",
				Transport: config.MCPTransportHTTP,
				URL:       "https://example.com/mcp",
			},
		},
		ToolAllowlist: []string{"search_memory"},
	}
	data, err := renderConfigTOML(records)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, `[mcp_servers.pandorx]`) {
		t.Errorf("missing pandorx: %s", content)
	}
	if !strings.Contains(content, `[mcp_servers.remote]`) {
		t.Errorf("missing remote: %s", content)
	}
	if !strings.Contains(content, `--tool-allowlist=search_memory`) {
		t.Errorf("missing allowlist: %s", content)
	}
}
