package apply_skills

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestApplyPublishesMCPServersToAntigravity(t *testing.T) {
	temp := t.TempDir()
	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentAntigravity},
					MCPServers: []string{"docs-server", "context7"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []governance.MCPServer{
			{
				ID:        "docs-server",
				Transport: governance.MCPTransportStdio,
				Command:   []string{"docs-server", "mcp", "serve"},
			},
			{
				ID:        "context7",
				Transport: governance.MCPTransportHTTP,
				URL:       "https://mcp.context7.com/mcp",
			},
		},
	}

	service := NewService(
		manifest,
		catalog,
		fakeEnvironment{home: temp},
		agents.Registry(),
	)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	if len(report.PublishedMCP) != 2 {
		t.Fatalf("expected 2 published MCP servers, got %d", len(report.PublishedMCP))
	}

	configFile := filepath.Join(temp, ".gemini/config/mcp_config.json")
	data, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatalf("failed to read written mcp_config.json: %v", err)
	}

	var parsed antigravityMCPConfig
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to parse mcp_config.json: %v", err)
	}

	pandorxEntry, ok := parsed.MCPServers["docs-server"]
	if !ok {
		t.Fatalf("mcpServers does not contain 'pandorx'")
	}
	if pandorxEntry.Command != "docs-server" || len(pandorxEntry.Args) != 2 || pandorxEntry.Args[0] != "mcp" {
		t.Errorf("unexpected pandorx entry: %+v", pandorxEntry)
	}

	context7Entry, ok := parsed.MCPServers["context7"]
	if !ok {
		t.Fatalf("mcpServers does not contain 'context7'")
	}
	if context7Entry.URL != "https://mcp.context7.com/mcp" {
		t.Errorf("unexpected context7 URL: %s", context7Entry.URL)
	}
	if context7Entry.Type != "http" {
		t.Errorf("unexpected context7 type: %q, want http", context7Entry.Type)
	}
}

func TestApplyPublishesMCPServersToClaudePreservingExistingConfig(t *testing.T) {
	temp := t.TempDir()
	claudeConfigFile := filepath.Join(temp, ".claude.json")

	// Pre-populate ~/.claude.json with existing tokens and user config
	initialJSON := `{
  "primaryApiKey": "sk-ant-test-token-12345",
  "oauthAccount": {
    "accountUuid": "user-uuid-abc",
    "emailAddress": "user@example.com"
  },
  "autoUpdatesDisabled": true,
  "mcpServers": {
    "preexisting": {
      "command": "custom-tool",
      "args": ["run"]
    }
  }
}`
	if err := os.WriteFile(claudeConfigFile, []byte(initialJSON), 0o600); err != nil {
		t.Fatalf("failed to pre-populate .claude.json: %v", err)
	}

	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentClaude},
					MCPServers: []string{"docs-server", "context7"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []governance.MCPServer{
			{
				ID:        "docs-server",
				Transport: governance.MCPTransportStdio,
				Command:   []string{"docs-server", "mcp", "serve"},
			},
			{
				ID:        "context7",
				Transport: governance.MCPTransportHTTP,
				URL:       "https://mcp.context7.com/mcp",
			},
		},
	}

	service := NewService(
		manifest,
		catalog,
		fakeEnvironment{home: temp},
		agents.Registry(),
	)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	if len(report.PublishedMCP) != 2 {
		t.Fatalf("expected 2 published MCP servers, got %d", len(report.PublishedMCP))
	}

	data, err := os.ReadFile(claudeConfigFile)
	if err != nil {
		t.Fatalf("failed to read .claude.json: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to parse updated .claude.json: %v", err)
	}

	// Verify preservation of existing user keys
	if parsed["primaryApiKey"] != "sk-ant-test-token-12345" {
		t.Errorf("primaryApiKey was overwritten or lost: %v", parsed["primaryApiKey"])
	}
	if parsed["autoUpdatesDisabled"] != true {
		t.Errorf("autoUpdatesDisabled was overwritten or lost: %v", parsed["autoUpdatesDisabled"])
	}
	oauth, ok := parsed["oauthAccount"].(map[string]any)
	if !ok || oauth["emailAddress"] != "user@example.com" {
		t.Errorf("oauthAccount was corrupted: %v", parsed["oauthAccount"])
	}

	// Verify MCP servers
	rawMCPServers, ok := parsed["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("mcpServers is missing or not an object: %v", parsed["mcpServers"])
	}

	// Pre-existing server retained
	if _, ok := rawMCPServers["preexisting"]; !ok {
		t.Errorf("pre-existing MCP server was removed: %v", rawMCPServers)
	}

	// pandorx server added
	pandorxRaw, ok := rawMCPServers["docs-server"].(map[string]any)
	if !ok {
		t.Fatalf("pandorx MCP server missing")
	}
	if pandorxRaw["command"] != "docs-server" {
		t.Errorf("pandorx command mismatch: %v", pandorxRaw["command"])
	}

	// context7 server added
	context7Raw, ok := rawMCPServers["context7"].(map[string]any)
	if !ok {
		t.Fatalf("context7 MCP server missing")
	}
	if context7Raw["url"] != "https://mcp.context7.com/mcp" {
		t.Errorf("context7 url mismatch: %v", context7Raw["url"])
	}
	if context7Raw["type"] != "http" {
		t.Errorf("context7 type mismatch: %v, want http", context7Raw["type"])
	}

	// Idempotency: re-running Apply should result in ActionUnchanged
	report2, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("second Apply failed: %v", err)
	}
	for _, pub := range report2.PublishedMCP {
		if pub.Action != ActionUnchanged {
			t.Errorf("expected ActionUnchanged on second run, got %s for server %s", pub.Action, pub.Server)
		}
	}
}

func TestApplyPublishesMCPServersToCodex(t *testing.T) {
	temp := t.TempDir()
	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentCodex},
					MCPServers: []string{"docs-server", "context7"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []governance.MCPServer{
			{
				ID:        "docs-server",
				Transport: governance.MCPTransportStdio,
				Command:   []string{"docs-server", "mcp", "serve"},
			},
			{
				ID:        "context7",
				Transport: governance.MCPTransportHTTP,
				URL:       "https://mcp.context7.com/mcp",
			},
		},
	}

	service := NewService(
		manifest,
		catalog,
		fakeEnvironment{home: temp},
		agents.Registry(),
	)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	if len(report.PublishedMCP) != 2 {
		t.Fatalf("expected 2 published MCP servers, got %d", len(report.PublishedMCP))
	}

	configFile := filepath.Join(temp, ".codex", "config.toml")
	data, err := os.ReadFile(configFile)
	if err != nil {
		t.Fatalf("failed to read written config.toml: %v", err)
	}

	content := string(data)

	// Verify [mcp_servers.docs-server] section exists with correct values:
	// Codex reads command as a string and args as an array, with no type.
	pandorxSection := "[mcp_servers.docs-server]"
	if !strings.Contains(content, pandorxSection) {
		t.Fatalf("missing [mcp_servers.docs-server] section in config.toml")
	}
	if !strings.Contains(content, `command = "docs-server"`) {
		t.Fatalf("missing command = \"pandorx\" in [mcp_servers.docs-server] section")
	}
	if !strings.Contains(content, `args = ["mcp", "serve"]`) {
		t.Fatalf("missing args = [\"mcp\", \"serve\"] in [mcp_servers.docs-server] section")
	}
	if strings.Contains(content, `type = "stdio"`) {
		t.Fatalf("Codex section must not carry a type key:\n%s", content)
	}

	// Verify [mcp_servers.context7] section exists with correct values
	context7Section := "[mcp_servers.context7]"
	if !strings.Contains(content, context7Section) {
		t.Fatalf("missing [mcp_servers.context7] section in config.toml")
	}
	if !strings.Contains(content, `url = "https://mcp.context7.com/mcp"`) {
		t.Fatalf("missing url = \"https://mcp.context7.com/mcp\" in [mcp_servers.context7] section")
	}
	if strings.Contains(content, `type = "http"`) {
		t.Fatalf("Codex section must not carry a type key:\n%s", content)
	}
}

// TestApplyPublishesMCPServersToMCode publishes MCP servers to mcode's
// ~/.minimax/mcp.json with the JSON mcpServers format.
func TestApplyPublishesMCPServersToMCode(t *testing.T) {
	temp := t.TempDir()
	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentMCode},
					MCPServers: []string{"docs-server"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []governance.MCPServer{
			{
				ID:        "docs-server",
				Transport: governance.MCPTransportStdio,
				Command:   []string{"docs-server", "mcp", "stdio"},
			},
		},
	}

	service := NewService(
		manifest,
		catalog,
		fakeEnvironment{home: temp},
		agents.Registry(),
	)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	if len(report.PublishedMCP) != 1 {
		t.Fatalf("expected 1 published MCP server, got %d", len(report.PublishedMCP))
	}

	mcpConfigFile := filepath.Join(temp, ".minimax", "mcp.json")
	data, err := os.ReadFile(mcpConfigFile)
	if err != nil {
		t.Fatalf("failed to read written mcp.json: %v", err)
	}

	t.Logf("mcp.json content:\n%s", string(data))

	var parsedMCode map[string]any
	if err := json.Unmarshal(data, &parsedMCode); err != nil {
		t.Fatalf("failed to parse mcp.json: %v", err)
	}
	rawServers, ok := parsedMCode["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("mcpServers key missing or not an object: %v", parsedMCode["mcpServers"])
	}
	pandorxRaw, ok := rawServers["docs-server"].(map[string]any)
	if !ok {
		t.Fatalf("pandorx MCP server missing from mcp.json: %v", rawServers)
	}
	if pandorxRaw["command"] != "docs-server" {
		t.Errorf("pandorx command mismatch: %v, want pandorx", pandorxRaw["command"])
	}
	if pandorxRaw["type"] != "stdio" {
		t.Errorf("pandorx type mismatch: %v, want stdio", pandorxRaw["type"])
	}
}

// TestApplyPublishesMCPServersToOpenCode publishes MCP servers to OpenCode's
// ~/.config/opencode/opencode.json with the JSON mcp format (command as array).
func TestApplyPublishesMCPServersToOpenCode(t *testing.T) {
	temp := t.TempDir()
	// Pre-populate opencode.json with existing config to preserve
	opencodeConfigFile := filepath.Join(temp, ".config", "opencode", "opencode.json")
	initialJSON := `{
  "agent": "default",
  "default_agent": "default",
  "mcpServers": {
    "preexisting": {
      "url": "https://old-server.com"
    }
  },
  "permission": "allow",
  "share": false
}`
	if err := os.MkdirAll(filepath.Dir(opencodeConfigFile), 0o755); err != nil {
		t.Fatalf("failed to create config directory: %v", err)
	}
	if err := os.WriteFile(opencodeConfigFile, []byte(initialJSON), 0o600); err != nil {
		t.Fatalf("failed to pre-populate opencode.json: %v", err)
	}

	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentOpenCode},
					MCPServers: []string{"docs-server"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []governance.MCPServer{
			{
				ID:        "docs-server",
				Transport: governance.MCPTransportStdio,
				Command:   []string{"docs-server", "mcp", "stdio"},
			},
		},
	}

	service := NewService(
		manifest,
		catalog,
		fakeEnvironment{home: temp},
		agents.Registry(),
	)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	if len(report.PublishedMCP) != 1 {
		t.Fatalf("expected 1 published MCP server, got %d", len(report.PublishedMCP))
	}

	data, err := os.ReadFile(opencodeConfigFile)
	if err != nil {
		t.Fatalf("failed to read written opencode.json: %v", err)
	}

	content := string(data)

	// Verify the "mcp" key was added/updated
	if !strings.Contains(content, `"mcp"`) {
		t.Fatalf("missing 'mcp' key in opencode.json")
	}

	var parsedOC map[string]any
	if err := json.Unmarshal(data, &parsedOC); err != nil {
		t.Fatalf("failed to parse opencode.json: %v", err)
	}

	rawMCP, ok := parsedOC["mcp"].(map[string]any)
	if !ok {
		t.Fatalf("mcp key missing or not an object: %v", parsedOC["mcp"])
	}
	pandorxOC, ok := rawMCP["docs-server"].(map[string]any)
	if !ok {
		t.Fatalf("pandorx missing from mcp dict: %v", rawMCP)
	}
	if pandorxOC["type"] != "local" {
		t.Errorf("pandorx type mismatch: %v, want local", pandorxOC["type"])
	}
	cmd, _ := pandorxOC["command"].([]any)
	if len(cmd) != 3 || cmd[0] != "docs-server" || cmd[1] != "mcp" || cmd[2] != "stdio" {
		t.Errorf("pandorx command mismatch: %v", cmd)
	}
	if pandorxOC["enabled"] != true {
		t.Errorf("pandorx enabled mismatch: %v, want true", pandorxOC["enabled"])
	}

	// Verify existing config was preserved (agent, default_agent, permission, share)
	if parsedOC["agent"] != "default" {
		t.Fatalf("'agent' key was lost in opencode.json: %v", parsedOC["agent"])
	}
	if parsedOC["default_agent"] != "default" {
		t.Fatalf("'default_agent' key was lost in opencode.json: %v", parsedOC["default_agent"])
	}
	if parsedOC["permission"] != "allow" {
		t.Fatalf("'permission' key was lost in opencode.json: %v", parsedOC["permission"])
	}
	if parsedOC["share"] != false {
		t.Fatalf("'share' key was lost in opencode.json: %v", parsedOC["share"])
	}
}

func TestApplySkillsSkipsMCPWhenMultiProviderDelegationDisabled(t *testing.T) {
	home := t.TempDir()
	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Version: 2,
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentClaude},
					MCPServers: []string{"docs-server"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []governance.MCPServer{{ID: "docs-server", Command: []string{"docs-server"}}},
	}
	env := fakeEnvironment{home: home}
	descriptors := agents.Registry()

	svc := NewService(manifest, catalog, env, descriptors)
	multiDisabled := false
	report, err := svc.Apply(context.Background(), Request{
		MultiProviderDelegation: &multiDisabled,
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if len(report.PublishedMCP) != 0 {
		t.Fatalf("expected 0 published MCP servers, got: %d", len(report.PublishedMCP))
	}

	foundSkipped := false
	for _, sk := range report.Skipped {
		if strings.Contains(sk.Reason, "multi-provider delegation is disabled") {
			foundSkipped = true
			break
		}
	}
	if !foundSkipped {
		t.Errorf("expected skipped reason to mention multi-provider delegation disabled, got: %+v", report.Skipped)
	}
}
