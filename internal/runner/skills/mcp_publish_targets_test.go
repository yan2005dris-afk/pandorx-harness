package skills

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/agents"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
)

// TestMCPFormatsPerAgent covers S4: each agent declares its own format and
// the publisher writes that format. It also covers S1 (mcode keeps the rest
// of its JSON) and the byte-for-byte preservation of S2/S3.
func TestMCPFormatsPerAgent(t *testing.T) {
	cases := []struct {
		name       string
		agent      agents.AgentID
		configFile string
		seed       string
		afterSeed  bool
	}{
		{name: "mcode JSON mcpServers with type stdio", agent: agents.AgentMCode, configFile: ".minimax/mcp.json"},
		{name: "codex TOML mcp_servers", agent: agents.AgentCodex, configFile: ".codex/config.toml"},
		{name: "opencode JSON mcp with array command", agent: agents.AgentOpenCode, configFile: ".config/opencode/opencode.json"},
		{name: "junie JSON mcpServers with type stdio", agent: agents.AgentJunie, configFile: ".junie/mcp/mcp.json"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			temp := t.TempDir()
			manifest := &fakeManifest{
				manifest: agents.Manifest{
					Global: agents.ManifestScope{
						Targets: agents.ManifestTargets{
							Agents:     []agents.AgentID{tc.agent},
							MCPServers: []string{"docs-server"},
						},
					},
				},
			}
			catalog := fakeCatalog{
				servers: []capabilities.MCPServer{
					{ID: "docs-server", Transport: capabilities.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
				},
			}
			service := NewService(manifest, catalog, fakeEnvironment{home: temp}, agents.Registry())
			report, err := service.Apply(context.Background(), Request{})
			if err != nil {
				t.Fatalf("Apply failed: %v", err)
			}
			if len(report.PublishedMCP) != 1 {
				t.Fatalf("expected 1 published MCP server, got %d", len(report.PublishedMCP))
			}
			configFile := filepath.Join(temp, filepath.FromSlash(tc.configFile))
			data, err := os.ReadFile(configFile)
			if err != nil {
				t.Fatalf("failed to read %s: %v", configFile, err)
			}
			content := string(data)

			switch tc.agent {
			case agents.AgentMCode, agents.AgentJunie:
				var parsed map[string]any
				if err := json.Unmarshal(data, &parsed); err != nil {
					t.Fatalf("mcp.json does not parse: %v", err)
				}
				raw, ok := parsed["mcpServers"].(map[string]any)
				if !ok {
					t.Fatalf("mcpServers missing: %v", parsed)
				}
				entry, ok := raw["docs-server"].(map[string]any)
				if !ok {
					t.Fatalf("pandorx missing: %v", raw)
				}
				if entry["command"] != "docs-server" || entry["type"] != "stdio" {
					t.Fatalf("unexpected mcode entry: %v", entry)
				}
				args, _ := entry["args"].([]any)
				if len(args) != 2 || args[0] != "mcp" || args[1] != "stdio" {
					t.Fatalf("unexpected args: %v", entry["args"])
				}
			case agents.AgentCodex:
				if !strings.Contains(content, "[mcp_servers.docs-server]") {
					t.Fatalf("missing section:\n%s", content)
				}
				if !strings.Contains(content, `command = "docs-server"`) {
					t.Fatalf("missing command:\n%s", content)
				}
				if !strings.Contains(content, `args = ["mcp", "stdio"]`) {
					t.Fatalf("missing args:\n%s", content)
				}
			case agents.AgentOpenCode:
				var parsed map[string]any
				if err := json.Unmarshal(data, &parsed); err != nil {
					t.Fatalf("opencode.json does not parse: %v", err)
				}
				raw, ok := parsed["mcp"].(map[string]any)
				if !ok {
					t.Fatalf("mcp key missing: %v", parsed)
				}
				entry, ok := raw["docs-server"].(map[string]any)
				if !ok {
					t.Fatalf("pandorx missing: %v", raw)
				}
				if entry["type"] != "local" || entry["enabled"] != true {
					t.Fatalf("unexpected type/enabled: %v", entry)
				}
				cmd, _ := entry["command"].([]any)
				if len(cmd) != 3 || cmd[0] != "docs-server" || cmd[1] != "mcp" || cmd[2] != "stdio" {
					t.Fatalf("unexpected command: %v", entry["command"])
				}
			}
		})
	}
}

// TestMCPMCodePreservesExistingJSON covers S1: publishing in mcode keeps the
// rest of the JSON and the entries the person added by hand.
func TestMCPMCodePreservesExistingJSON(t *testing.T) {
	temp := t.TempDir()
	mcodeFile := filepath.Join(temp, ".minimax", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(mcodeFile), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := `{
  "other": true,
  "mcpServers": {
    "by-hand": { "command": "custom", "type": "stdio" }
  }
}`
	if err := os.WriteFile(mcodeFile, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := &fakeManifest{manifest: agents.Manifest{
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{Agents: []agents.AgentID{agents.AgentMCode}, MCPServers: []string{"docs-server"}},
		},
	}}
	catalog := fakeCatalog{servers: []capabilities.MCPServer{
		{ID: "docs-server", Transport: capabilities.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
	}}
	service := NewService(manifest, catalog, fakeEnvironment{home: temp}, agents.Registry())
	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	data, err := os.ReadFile(mcodeFile)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["other"] != true {
		t.Fatalf("other key was lost: %v", parsed)
	}
	servers, _ := parsed["mcpServers"].(map[string]any)
	if _, ok := servers["by-hand"]; !ok {
		t.Fatalf("hand-written server was lost: %v", servers)
	}
	if _, ok := servers["docs-server"]; !ok {
		t.Fatalf("pandorx missing: %v", servers)
	}
}

// TestMCPCodexPreservesConfigTOML covers S2: a real config.toml with
// comments, projects and hooks.state survives a publication with only the new
// block added.
func TestMCPCodexPreservesConfigTOML(t *testing.T) {
	temp := t.TempDir()
	codexFile := filepath.Join(temp, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexFile), 0o755); err != nil {
		t.Fatal(err)
	}
	seed := `# Codex personal config
model = "gpt-6-luna"

[features]
multi_agent = true

[agents]
max_depth = 2

[projects."/home/person/work"]
trust_level = "trusted"

[hooks.state]
[hooks.state."/home/person/.codex/hooks.json:post_tool_use:0:0"]
trusted_hash = "sha256:abc123"
`
	if err := os.WriteFile(codexFile, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := &fakeManifest{manifest: agents.Manifest{
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{Agents: []agents.AgentID{agents.AgentCodex}, MCPServers: []string{"docs-server"}},
		},
	}}
	catalog := fakeCatalog{servers: []capabilities.MCPServer{
		{ID: "docs-server", Transport: capabilities.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
	}}
	service := NewService(manifest, catalog, fakeEnvironment{home: temp}, agents.Registry())
	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	data, err := os.ReadFile(codexFile)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, want := range []string{
		"# Codex personal config",
		`model = "gpt-6-luna"`,
		"[features]",
		"[agents]",
		`[projects."/home/person/work"]`,
		"[hooks.state]",
		"sha256:abc123",
		"[mcp_servers.docs-server]",
		`command = "docs-server"`,
		`args = ["mcp", "stdio"]`,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("missing %q:\n%s", want, content)
		}
	}
	// Preservation is byte for byte outside the new blocks: the seed is the
	// content minus the appended MCP and sandbox writable_roots blocks.
	withoutBlock := strings.Replace(content, "\n[mcp_servers.docs-server]\nargs = [\"mcp\", \"stdio\"]\ncommand = \"docs-server\"\n", "", 1)
	// Block is sorted (args before command); find whichever form was written.
	if withoutBlock == content {
		withoutBlock = strings.Replace(content, "\n[mcp_servers.docs-server]\ncommand = \"docs-server\"\nargs = [\"mcp\", \"stdio\"]\n", "", 1)
	}
	sandboxBlock := "\n[sandbox_workspace_write]\nwritable_roots = [" + tomlQuoteString(filepath.Join(temp, ".pandorx")) + "]\n"
	if !strings.Contains(withoutBlock, sandboxBlock) {
		t.Fatalf("missing codex sandbox writable_roots block %q:\n%s", sandboxBlock, content)
	}
	withoutBlock = strings.Replace(withoutBlock, sandboxBlock, "", 1)
	if withoutBlock != seed {
		// The writer may add a trailing newline: compare trimmed.
		if strings.TrimRight(withoutBlock, "\n") != strings.TrimRight(seed, "\n") {
			t.Fatalf("seed did not survive byte for byte:\n--- seed ---\n%s\n--- got ---\n%s", seed, withoutBlock)
		}
	}
}

// TestMCPIdempotent covers S5: publishing twice leaves one entry per server
// and reports Unchanged on the second run.
func TestMCPIdempotent(t *testing.T) {
	cases := []struct {
		name       string
		agent      agents.AgentID
		configFile string
	}{
		{name: "mcode", agent: agents.AgentMCode, configFile: ".minimax/mcp.json"},
		{name: "codex", agent: agents.AgentCodex, configFile: ".codex/config.toml"},
		{name: "opencode", agent: agents.AgentOpenCode, configFile: ".config/opencode/opencode.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			temp := t.TempDir()
			manifest := &fakeManifest{manifest: agents.Manifest{
				Global: agents.ManifestScope{
					Targets: agents.ManifestTargets{Agents: []agents.AgentID{tc.agent}, MCPServers: []string{"docs-server", "context7"}},
				},
			}}
			catalog := fakeCatalog{servers: []capabilities.MCPServer{
				{ID: "docs-server", Transport: capabilities.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
				{ID: "context7", Transport: capabilities.MCPTransportHTTP, URL: "https://mcp.context7.com/mcp"},
			}}
			service := NewService(manifest, catalog, fakeEnvironment{home: temp}, agents.Registry())
			report1, err := service.Apply(context.Background(), Request{})
			if err != nil {
				t.Fatalf("first Apply failed: %v", err)
			}
			report2, err := service.Apply(context.Background(), Request{})
			if err != nil {
				t.Fatalf("second Apply failed: %v", err)
			}
			if len(report1.PublishedMCP) != 2 || len(report2.PublishedMCP) != 2 {
				t.Fatalf("expected 2 publications per run, got %d and %d", len(report1.PublishedMCP), len(report2.PublishedMCP))
			}
			for _, pub := range report2.PublishedMCP {
				if pub.Action != ActionUnchanged {
					t.Fatalf("expected Unchanged on second run for %s, got %s", pub.Server, pub.Action)
				}
			}
			configFile := filepath.Join(temp, filepath.FromSlash(tc.configFile))
			data, err := os.ReadFile(configFile)
			if err != nil {
				t.Fatal(err)
			}
			content := string(data)
			switch tc.agent {
			case agents.AgentMCode, agents.AgentOpenCode:
				key := "mcpServers"
				if tc.agent == agents.AgentOpenCode {
					key = "mcp"
				}
				var parsed map[string]any
				if err := json.Unmarshal(data, &parsed); err != nil {
					t.Fatal(err)
				}
				dict, ok := parsed[key].(map[string]any)
				if !ok {
					t.Fatalf("%s missing", key)
				}
				if len(dict) != 2 {
					t.Fatalf("expected 2 entries after two publishes, got %d: %v", len(dict), dict)
				}
			case agents.AgentCodex:
				for _, id := range []string{"docs-server", "context7"} {
					count := 0
					for _, line := range strings.Split(content, "\n") {
						if line == "[mcp_servers."+id+"]" {
							count++
						}
					}
					if count != 1 {
						t.Fatalf("expected one [mcp_servers.%s], got %d:\n%s", id, count, content)
					}
				}
			}
		})
	}
}

// TestMCPPublicationCarriesNoSecrets covers S7: the published stdio entry
// carries no token and no environment secret name, even when the catalog
// entry holds EnvRefs.
func TestMCPPublicationCarriesNoSecrets(t *testing.T) {
	cases := []struct {
		name       string
		agent      agents.AgentID
		configFile string
	}{
		{name: "mcode", agent: agents.AgentMCode, configFile: ".minimax/mcp.json"},
		{name: "codex", agent: agents.AgentCodex, configFile: ".codex/config.toml"},
		{name: "opencode", agent: agents.AgentOpenCode, configFile: ".config/opencode/opencode.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			temp := t.TempDir()
			manifest := &fakeManifest{manifest: agents.Manifest{
				Global: agents.ManifestScope{
					Targets: agents.ManifestTargets{Agents: []agents.AgentID{tc.agent}, MCPServers: []string{"docs-server"}},
				},
			}}
			catalog := fakeCatalog{servers: []capabilities.MCPServer{
				{
					ID: "docs-server", Transport: capabilities.MCPTransportStdio,
					Command: []string{"docs-server", "mcp", "stdio"},
					EnvRefs: map[string]string{"PANDORX_SECRET_TOKEN": "env://PANDORX_SECRET_TOKEN"},
				},
			}}
			service := NewService(manifest, catalog, fakeEnvironment{home: temp}, agents.Registry())
			if _, err := service.Apply(context.Background(), Request{}); err != nil {
				t.Fatalf("Apply failed: %v", err)
			}
			data, err := os.ReadFile(filepath.Join(temp, filepath.FromSlash(tc.configFile)))
			if err != nil {
				t.Fatal(err)
			}
			content := string(data)
			for _, forbidden := range []string{"PANDORX_SECRET_TOKEN", "sk-", "token"} {
				if strings.Contains(content, forbidden) {
					t.Fatalf("published file leaks %q:\n%s", forbidden, content)
				}
			}
		})
	}
}

// TestMCPVerifyRevertCycle covers S6: publishing records the entries in the
// manifest, --verify finds them there, and --revert removes only them.
func TestMCPVerifyRevertCycle(t *testing.T) {
	cases := []struct {
		name       string
		agent      agents.AgentID
		configFile string
		removedKey string
	}{
		{name: "mcode", agent: agents.AgentMCode, configFile: ".minimax/mcp.json", removedKey: "docs-server"},
		{name: "codex", agent: agents.AgentCodex, configFile: ".codex/config.toml", removedKey: "[mcp_servers.docs-server]"},
		{name: "opencode", agent: agents.AgentOpenCode, configFile: ".config/opencode/opencode.json", removedKey: "docs-server"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			temp := t.TempDir()
			mcpFile := filepath.Join(temp, filepath.FromSlash(tc.configFile))
			// Seed unrelated content that must survive the whole cycle.
			switch tc.agent {
			case agents.AgentCodex:
				if err := os.MkdirAll(filepath.Dir(mcpFile), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(mcpFile, []byte("model = \"sonnet\"\n\n[mcp_servers.by-hand]\ncommand = \"by-hand\"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			case agents.AgentMCode:
				if err := os.MkdirAll(filepath.Dir(mcpFile), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(mcpFile, []byte("{\"other\": true, \"mcpServers\": {\"by-hand\": {\"command\": \"by-hand\", \"type\": \"stdio\"}}}"), 0o600); err != nil {
					t.Fatal(err)
				}
			case agents.AgentOpenCode:
				if err := os.MkdirAll(filepath.Dir(mcpFile), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(mcpFile, []byte("{\"agent\": \"keep-me\", \"mcp\": {\"by-hand\": {\"type\": \"local\", \"command\": [\"by-hand\"], \"enabled\": true}}}"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			manifest := &fakeManifest{manifest: agents.Manifest{
				Global: agents.ManifestScope{
					Targets: agents.ManifestTargets{Agents: []agents.AgentID{tc.agent}, MCPServers: []string{"docs-server"}},
				},
			}}
			catalog := fakeCatalog{servers: []capabilities.MCPServer{
				{ID: "docs-server", Transport: capabilities.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
			}}
			service := NewService(manifest, catalog, fakeEnvironment{home: temp}, agents.Registry())
			report, err := service.Apply(context.Background(), Request{})
			if err != nil {
				t.Fatalf("Apply failed: %v", err)
			}
			if len(report.PublishedMCP) != 1 {
				t.Fatalf("expected 1 publication, got %d", len(report.PublishedMCP))
			}
			// Manifest recorded the publication.
			_, exists, err := manifest.Read(context.Background())
			if err != nil || !exists {
				t.Fatalf("manifest read failed: %v", err)
			}
			recorded, _, _ := manifest.Read(context.Background())
			agentRecord, ok := recorded.Global.Published[tc.agent]
			if !ok || len(agentRecord.MCPServers) != 1 || agentRecord.MCPServers[0].ID != "docs-server" {
				t.Fatalf("manifest did not record the MCP publication: %+v", recorded.Global.Published)
			}
			if agentRecord.MCPServers[0].Digest == "" {
				t.Fatalf("manifest publication has no digest")
			}
			// --verify finds the entry.
			verification, err := service.Verify(context.Background())
			if err != nil {
				t.Fatalf("Verify failed: %v", err)
			}
			if len(verification.Problems) != 0 {
				for _, p := range verification.Problems {
					t.Logf("problem: %s %s %s", p.Check, p.Target, p.Reason)
				}
				t.Fatalf("Verify reported problems after Apply")
			}
			// --revert removes only pandorx.
			revertReport, err := service.Revert(context.Background(), Request{})
			if err != nil {
				t.Fatalf("Revert failed: %v", err)
			}
			foundRemoved := false
			for _, removed := range revertReport.Removed {
				if removed.Agent == tc.agent && removed.Skill == "docs-server" {
					foundRemoved = true
				}
			}
			if !foundRemoved {
				t.Fatalf("Revert did not report the pandorx removal: %+v", revertReport.Removed)
			}
			data, err := os.ReadFile(mcpFile)
			if err != nil {
				t.Fatal(err)
			}
			content := string(data)
			if strings.Contains(content, tc.removedKey) {
				t.Fatalf("reverted file still holds %q:\n%s", tc.removedKey, content)
			}
			// The person's own entry survives.
			if !strings.Contains(content, "by-hand") {
				t.Fatalf("hand-written entry was lost:\n%s", content)
			}
			switch tc.agent {
			case agents.AgentCodex:
				if !strings.Contains(content, `model = "sonnet"`) {
					t.Fatalf("config content was lost:\n%s", content)
				}
			case agents.AgentMCode:
				var parsed map[string]any
				if err := json.Unmarshal(data, &parsed); err != nil {
					t.Fatal(err)
				}
				if parsed["other"] != true {
					t.Fatalf("other key was lost: %v", parsed)
				}
			case agents.AgentOpenCode:
				var parsed map[string]any
				if err := json.Unmarshal(data, &parsed); err != nil {
					t.Fatal(err)
				}
				if parsed["agent"] != "keep-me" {
					t.Fatalf("agent key was lost: %v", parsed)
				}
			}
		})
	}
}

// TestMCPClaudeDesktopPublishing verifies that when Claude Desktop config dir exists,
// MCP servers are published to both Claude Code (~/.claude.json) and Claude Desktop
// (claude_desktop_config.json), preserving existing desktop tools.
func TestMCPClaudeDesktopPublishing(t *testing.T) {
	temp := t.TempDir()

	// Simulate Claude Desktop directory existing on machine
	desktopDir := filepath.Join(temp, ".config", "Claude")
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	desktopConfigFile := filepath.Join(desktopDir, "claude_desktop_config.json")
	initialContent := `{"mcpServers":{"existing-tool":{"command":"node","args":["server.js"]}}}`
	if err := os.WriteFile(desktopConfigFile, []byte(initialContent), 0o644); err != nil {
		t.Fatal(err)
	}

	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentClaude},
					MCPServers: []string{"docs-server"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []capabilities.MCPServer{
			{ID: "docs-server", Transport: capabilities.MCPTransportStdio, Command: []string{"docs-server", "mcp", "stdio"}},
		},
	}
	service := NewService(manifest, catalog, fakeEnvironment{home: temp}, agents.Registry())
	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	// Verify both Claude Code and Claude Desktop got published
	if len(report.PublishedMCP) != 2 {
		t.Fatalf("expected 2 published MCP targets for Claude, got %d: %+v", len(report.PublishedMCP), report.PublishedMCP)
	}

	// 1. Verify Claude Code file
	codeData, err := os.ReadFile(filepath.Join(temp, ".claude.json"))
	if err != nil {
		t.Fatalf("read .claude.json: %v", err)
	}
	if !strings.Contains(string(codeData), "docs-server") {
		t.Fatalf("pandorx missing in .claude.json: %s", string(codeData))
	}

	// 2. Verify Claude Desktop file
	desktopData, err := os.ReadFile(desktopConfigFile)
	if err != nil {
		t.Fatalf("read claude_desktop_config.json: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(desktopData, &parsed); err != nil {
		t.Fatalf("claude_desktop_config.json invalid json: %v", err)
	}
	servers, ok := parsed["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("mcpServers missing in desktop config: %v", parsed)
	}
	if _, ok := servers["existing-tool"]; !ok {
		t.Fatalf("existing-tool was lost from desktop config: %v", servers)
	}
	if _, ok := servers["docs-server"]; !ok {
		t.Fatalf("pandorx missing from desktop config: %v", servers)
	}
}
