package mcode

import (
	"os"
	"path/filepath"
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
	// Verify skill file exists
	skillPath := filepath.Join(got.Args[1], "review", "SKILL.md")
	data, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read skill file: %v", err)
	}
	if !strings.Contains(string(data), "Review carefully") {
		t.Errorf("skill content missing description: %s", data)
	}
	// Verify permissions
	info, err := os.Stat(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	perm := info.Mode().Perm()
	if perm != 0o600 {
		t.Errorf("skill file perm = %o, want 0600", perm)
	}
	// Cleanup should remove the run directory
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
	// Verify MCP config content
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
	// Verify permissions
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

func TestMaterializeCapabilities_DirectoryPermissions(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Skills: []governance.Skill{
			{ID: "test-skill", Description: "Test", Source: "test"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Check the run directory permissions
	skillsDir := got.Args[1]
	runDir := filepath.Dir(filepath.Dir(skillsDir))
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

func TestMaterializeCapabilities_ToolAllowlist(t *testing.T) {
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
	data, err := os.ReadFile(got.Args[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `--tool-allowlist=search_memory,remember_project`) {
		t.Errorf("MCP config should contain tool allowlist: %s", data)
	}
	if err := got.Cleanup(); err != nil {
		t.Errorf("cleanup error: %v", err)
	}
}

func TestSafeSkillDirName(t *testing.T) {
	tests := []struct {
		in  string
		out string
		ok  bool
	}{
		{"review", "review", true},
		{"my:skill", "my-skill", true},
		{"", "", false},
		{"../escape", "", false},
		{"bad/path", "", false},
	}
	for _, tt := range tests {
		got, ok := safeSkillDirName(tt.in)
		if ok != tt.ok || got != tt.out {
			t.Errorf("safeSkillDirName(%q) = (%q, %v), want (%q, %v)", tt.in, got, ok, tt.out, tt.ok)
		}
	}
}
