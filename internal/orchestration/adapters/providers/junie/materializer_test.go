package junie

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

func TestMaterializeCapabilitiesNilReturnsNoop(t *testing.T) {
	mat, err := materializeCapabilities(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("materialize(nil): %v", err)
	}
	if len(mat.Args) != 0 {
		t.Fatalf("Args = %v, want empty", mat.Args)
	}
	if err := mat.Cleanup(); err != nil {
		t.Fatalf("Cleanup(nil): %v", err)
	}
}

func TestMaterializeCapabilitiesSkillsMCPAndAllowlist(t *testing.T) {
	workspace := t.TempDir()
	skillSrc := filepath.Join(t.TempDir(), "SKILL.md")
	if err := os.WriteFile(skillSrc, []byte("# Go Testing\n\nReal body\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	mat, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Profile:       governance.AgentProfile{ID: "implementer", Version: "1.0.0"},
		ToolAllowlist: []string{"search_memory", "remember_project"},
		Skills: []governance.Skill{
			{ID: "go-testing", Path: skillSrc, Description: "Fallback", Source: "builtin"},
			{ID: "pandorx:delegate", Description: "Delegate safely", Source: "builtin"},
		},
		MCPServers: []governance.MCPServer{
			{
				ID:        "pandorx",
				Transport: governance.MCPTransportStdio,
				Command:   []string{"pandorx", "mcp", "stdio"},
				EnvRefs:   map[string]string{"PANDORX_TOKEN": "env://PANDORX_TOKEN"},
			},
		},
	})
	if err != nil {
		t.Fatalf("materializeCapabilities: %v", err)
	}

	skillsDir, mcpDir := extractLocationFlags(mat.Args)
	if skillsDir == "" {
		t.Fatalf("missing --skill-location in Args: %v", mat.Args)
	}
	if mcpDir == "" {
		t.Fatalf("missing --mcp-location in Args: %v", mat.Args)
	}

	gotSkill, err := os.ReadFile(filepath.Join(skillsDir, "go-testing", "SKILL.md"))
	if err != nil {
		t.Fatalf("read copied skill: %v", err)
	}
	if string(gotSkill) != "# Go Testing\n\nReal body\n" {
		t.Errorf("copied skill = %q", string(gotSkill))
	}

	if _, err := os.ReadFile(filepath.Join(skillsDir, "pandorx-delegate", "SKILL.md")); err != nil {
		t.Fatalf("expected sanitized fallback skill: %v", err)
	}

	mcpRaw, err := os.ReadFile(filepath.Join(mcpDir, "mcp.json"))
	if err != nil {
		t.Fatalf("read mcp.json: %v", err)
	}
	var decoded struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(mcpRaw, &decoded); err != nil {
		t.Fatalf("decode mcp.json: %v", err)
	}
	entry, ok := decoded.MCPServers["pandorx"]
	if !ok {
		t.Fatalf("pandorx missing from mcp.json: %s", mcpRaw)
	}
	if entry.Command != "pandorx" {
		t.Errorf("command = %q, want pandorx", entry.Command)
	}
	if strings.Contains(string(mcpRaw), "delegate") {
		t.Fatalf("tool allowlist leak: delegate should not appear in %s", mcpRaw)
	}
	foundAllowlist := false
	for _, a := range entry.Args {
		if a == "--tool-allowlist=search_memory,remember_project" {
			foundAllowlist = true
		}
	}
	if !foundAllowlist {
		t.Errorf("args = %v, want --tool-allowlist=search_memory,remember_project", entry.Args)
	}
	if entry.Env["PANDORX_TOKEN"] != "${env://PANDORX_TOKEN}" {
		t.Errorf("env ref = %q", entry.Env["PANDORX_TOKEN"])
	}

	// Cleanup must remove the entire ephemeral run directory.
	runDir := filepath.Dir(mcpDir)
	if err := mat.Cleanup(); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if _, err := os.Stat(runDir); !os.IsNotExist(err) {
		t.Errorf("expected run dir %q to be deleted after Cleanup", runDir)
	}
}

func extractLocationFlags(args []string) (skillsDir, mcpDir string) {
	for i := 0; i < len(args)-1; i++ {
		switch args[i] {
		case "--skill-location":
			skillsDir = args[i+1]
		case "--mcp-location":
			mcpDir = args[i+1]
		}
	}
	return skillsDir, mcpDir
}

var _ = context.Background
