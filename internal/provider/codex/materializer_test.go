package codex

import (
	"os"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/provider"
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
	got, err := materializeCapabilities(workspace, &provider.CapabilityRecords{
		MCPServers: []capabilities.MCPServer{
			{
				ID:        "pandorx",
				Transport: capabilities.MCPTransportStdio,
				Command:   []string{"pandorx", "mcp", "stdio"},
			},
		},
		ToolAllowlist: []string{"search_memory", "remember_project"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Args) != 4 {
		t.Fatalf("expected 4 args (--config command, --config args), got %d: %v", len(got.Args), got.Args)
	}
	if got.Args[0] != "--config" || got.Args[1] != `mcp_servers.pandorx.command="pandorx"` {
		t.Errorf("unexpected command override args: %v", got.Args[:2])
	}
	if got.Args[2] != "--config" || got.Args[3] != `mcp_servers.pandorx.args=["mcp","stdio","--tool-allowlist=search_memory,remember_project"]` {
		t.Errorf("unexpected args override: %v", got.Args[2:4])
	}
	// Verify config.toml content in the ephemeral bundle
	data, err := os.ReadFile(got.ConfigPath)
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
	info, err := os.Stat(got.ConfigPath)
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
	got, err := materializeCapabilities(workspace, &provider.CapabilityRecords{
		Skills: []capabilities.Skill{
			{ID: "review", Description: "Review carefully", Source: "catalog"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Skills-only records must not emit invalid --config path overrides.
	if len(got.Args) != 0 {
		t.Fatalf("expected 0 --config override args when no MCP servers are configured, got %d: %v", len(got.Args), got.Args)
	}
	if got.RunDir == "" {
		t.Fatalf("expected non-empty RunDir")
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestMaterializeCapabilities_DirectoryPermissions(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, &provider.CapabilityRecords{
		MCPServers: []capabilities.MCPServer{
			{
				ID:        "test-server",
				Transport: capabilities.MCPTransportStdio,
				Command:   []string{"test"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(got.RunDir)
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
	records := &provider.CapabilityRecords{
		MCPServers: []capabilities.MCPServer{
			{
				ID:        "pandorx",
				Transport: capabilities.MCPTransportStdio,
				Command:   []string{"pandorx", "mcp", "stdio"},
			},
			{
				ID:        "remote",
				Transport: capabilities.MCPTransportHTTP,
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
