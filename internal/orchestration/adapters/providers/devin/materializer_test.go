package devin

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// write prepares a file with its parent directories.
func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("prepare %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("prepare %s: %v", path, err)
	}
}

func TestMaterializeCapabilities(t *testing.T) {
	workspace := t.TempDir()
	skillSource := filepath.Join(t.TempDir(), "SKILL.md")
	const skillBody = "---\nname: review\ndescription: Real\n---\n\nReview carefully.\n"
	write(t, skillSource, skillBody)
	const agentsBody = "# Project rules\n\nDo not rewrite me.\n"
	write(t, filepath.Join(workspace, "AGENTS.md"), agentsBody)

	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Skills: []governance.Skill{{ID: "review", Path: skillSource}},
		MCPServers: []governance.MCPServer{
			{ID: "tools", Transport: governance.MCPTransportStdio,
				Command: []string{"mcp-tool", "--safe"}, EnvRefs: map[string]string{"TOKEN": "env://SECRET_REF"}},
			{ID: "remote", Transport: governance.MCPTransportHTTP, URL: "https://mcp.example.com/mcp"},
		},
	})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(got.Args) != 0 {
		t.Fatalf("args = %#v, want none: Devin discovers the bundle from .devin", got.Args)
	}

	root := filepath.Join(workspace, ".pandorx", "materialized", "devin")
	if content, err := os.ReadFile(filepath.Join(root, "skills", "review", "SKILL.md")); err != nil || string(content) != skillBody {
		t.Fatalf("skill = %q, %v; want the real body", content, err)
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
	if got := decoded.MCPServers["tools"]["command"]; got != "mcp-tool" {
		t.Fatalf("command = %#v, want mcp-tool", got)
	}
	if got := decoded.MCPServers["tools"]["env"].(map[string]any)["TOKEN"]; got != "${env:SECRET_REF}" {
		t.Fatalf("env ref = %#v, want ${env:SECRET_REF}", got)
	}
	if got := decoded.MCPServers["remote"]["url"]; got != "https://mcp.example.com/mcp" {
		t.Fatalf("remote url = %#v", got)
	}
	if strings.Contains(string(config), "secret-value") {
		t.Fatal("config unexpectedly contains a secret value")
	}

	// The bundle is projected where Devin reads project configuration.
	for _, path := range []string{
		filepath.Join(workspace, ".devin", "skills", "review", "SKILL.md"),
		filepath.Join(workspace, ".devin", "mcp_config.local.json"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("projected %s: %v", path, err)
		}
	}

	if err := got.Cleanup(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".devin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".devin after cleanup: err = %v, want it removed", err)
	}
	// The canonical bundle is kept for inspection; only the projection is
	// ephemeral.
	if _, err := os.Stat(filepath.Join(root, "mcp.json")); err != nil {
		t.Fatalf("canonical bundle after cleanup: %v", err)
	}
	if err := got.Cleanup(); err != nil {
		t.Fatalf("second cleanup: %v", err)
	}
	if content, err := os.ReadFile(filepath.Join(workspace, "AGENTS.md")); err != nil || string(content) != agentsBody {
		t.Fatalf("AGENTS.md = %q, %v; want it untouched", content, err)
	}
}

func TestMaterializeCapabilitiesProfileless(t *testing.T) {
	workspace := t.TempDir()
	got, err := materializeCapabilities(workspace, nil)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if len(got.Args) != 0 || got.Cleanup == nil {
		t.Fatalf("got %#v, want no args and a safe cleanup", got)
	}
	if err := got.Cleanup(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".pandorx")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("nil records wrote to the workspace: err = %v", err)
	}
}

func TestMaterializeCarriesToolAllowlist(t *testing.T) {
	workspace := t.TempDir()
	_, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		ToolAllowlist: []string{"search_memory", "remember_project"},
		MCPServers: []governance.MCPServer{{
			ID: "pandorx", Transport: governance.MCPTransportStdio,
			Command: []string{"pandorx", "mcp", "stdio"},
		}},
	})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	config, err := os.ReadFile(filepath.Join(workspace, ".pandorx", "materialized", "devin", "mcp.json"))
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var decoded struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(config, &decoded); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	args, _ := decoded.MCPServers["pandorx"]["args"].([]any)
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

func TestMaterializePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows reports synthetic file modes; permissions are enforced by the ACL there")
	}
	workspace := t.TempDir()
	if _, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Skills: []governance.Skill{{ID: "review"}},
		MCPServers: []governance.MCPServer{{
			ID: "tools", Transport: governance.MCPTransportStdio, Command: []string{"mcp-tool"},
		}},
	}); err != nil {
		t.Fatalf("materialize: %v", err)
	}

	check := func(root string) {
		t.Helper()
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			want := os.FileMode(0o600)
			if entry.IsDir() {
				want = 0o700
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("%s permissions = %o, want %o", path, got, want)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	check(filepath.Join(workspace, ".pandorx", "materialized", "devin"))
	check(filepath.Join(workspace, ".devin"))
}

func TestMaterializeKeepsExistingProjectConfig(t *testing.T) {
	workspace := t.TempDir()
	existing := filepath.Join(workspace, ".devin", "mcp_config.local.json")
	const body = `{"mcpServers":{"mine":{"command":"keep"}}}`
	write(t, existing, body)

	got, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		MCPServers: []governance.MCPServer{{ID: "tools", Transport: governance.MCPTransportStdio, Command: []string{"mcp-tool"}}},
	})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if err := got.Cleanup(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if data, err := os.ReadFile(existing); err != nil || string(data) != body {
		t.Fatalf("existing MCP config = %q, %v; want it untouched", data, err)
	}
}

func TestMaterializeWithoutWorkspace(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	got, err := materializeCapabilities("", &run_flow.CapabilityRecords{
		Skills: []governance.Skill{{ID: "review", Description: "Review"}},
	})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	for _, path := range []string{
		filepath.Join(dir, ".pandorx", "materialized", "devin", "skills", "review", "SKILL.md"),
		filepath.Join(dir, ".devin", "skills", "review", "SKILL.md"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected %s: %v", path, err)
		}
	}
	if err := got.Cleanup(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}

func TestMaterializeSkipsUnsafeSkillIDs(t *testing.T) {
	workspace := t.TempDir()
	_, err := materializeCapabilities(workspace, &run_flow.CapabilityRecords{
		Skills: []governance.Skill{
			{ID: "../escape"}, {ID: "a/b"}, {ID: ".."}, {ID: "."}, {ID: ""}, {ID: "ok"},
		},
	})
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	root := filepath.Join(workspace, ".pandorx", "materialized", "devin", "skills")
	if _, err := os.Stat(filepath.Join(root, "ok", "SKILL.md")); err != nil {
		t.Fatalf("safe skill: %v", err)
	}
	for _, path := range []string{
		filepath.Join(root, "..", "escape"),
		filepath.Join(root, "a"),
		filepath.Join(root, "SKILL.md"),
	} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s was written for an unsafe id: err = %v", path, err)
		}
	}
}
