package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// materializedCapabilities is the provider-facing result of rendering a
// profile. EnvRefs are deliberately represented as references in the config;
// this boundary never reads or persists their secret values.
type materializedCapabilities struct {
	Args []string
	Env  []string
}

func materializeCapabilities(workspace string, records *run_flow.CapabilityRecords) (materializedCapabilities, error) {
	if records == nil {
		return materializedCapabilities{}, nil
	}
	if workspace == "" {
		workspace = "."
	}
	root, err := filepath.Abs(filepath.Join(workspace, ".pandorx", "materialized", ProviderName))
	if err != nil {
		return materializedCapabilities{}, fmt.Errorf("claude: materialization path: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return materializedCapabilities{}, fmt.Errorf("claude: create materialization directory: %w", err)
	}

	result := materializedCapabilities{}
	for _, skill := range records.Skills {
		dir := filepath.Join(root, "skills", skill.ID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return materializedCapabilities{}, fmt.Errorf("claude: create skill %q: %w", skill.ID, err)
		}
		content := fmt.Sprintf("# %s\n\n%s\n\nSource: %s\n", skill.ID, skill.Description, skill.Source)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o600); err != nil {
			return materializedCapabilities{}, fmt.Errorf("claude: write skill %q: %w", skill.ID, err)
		}
		result.Args = append(result.Args, dir)
	}

	if len(records.MCPServers) == 0 {
		if len(result.Args) > 0 {
			result.Args = append([]string{"--add-dir"}, result.Args...)
		}
		return result, nil
	}
	config := struct {
		MCPServers map[string]any `json:"mcpServers"`
	}{MCPServers: make(map[string]any, len(records.MCPServers))}
	for _, server := range records.MCPServers {
		entry := map[string]any{}
		if server.Transport == governance.MCPTransportStdio {
			if len(server.Command) > 0 {
				entry["command"] = server.Command[0]
				args := append([]string{}, server.Command[1:]...)
				// The pandorx MCP server enforces the role allowlist from the
				// command line. Hand it the list so a delegated role cannot
				// see tools the plan vetoes, such as delegate.
				if server.ID == "pandorx" && len(records.ToolAllowlist) > 0 {
					args = append(args, "--tool-allowlist="+strings.Join(records.ToolAllowlist, ","))
				}
				if len(args) > 0 {
					entry["args"] = args
				}
			}
		} else {
			entry["url"] = server.URL
		}
		if len(server.EnvRefs) > 0 {
			env := make(map[string]string, len(server.EnvRefs))
			keys := make([]string, 0, len(server.EnvRefs))
			for key := range server.EnvRefs {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				env[key] = "${" + server.EnvRefs[key] + "}"
			}
			entry["env"] = env
		}
		config.MCPServers[server.ID] = entry
	}
	configPath := filepath.Join(root, "mcp.json")
	payload, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return materializedCapabilities{}, fmt.Errorf("claude: encode MCP config: %w", err)
	}
	if err := os.WriteFile(configPath, append(payload, '\n'), 0o600); err != nil {
		return materializedCapabilities{}, fmt.Errorf("claude: write MCP config: %w", err)
	}
	if len(result.Args) > 0 {
		result.Args = append([]string{"--add-dir"}, result.Args...)
	}
	result.Args = append(result.Args, "--mcp-config", configPath)
	return result, nil
}
