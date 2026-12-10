package materializer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

const claudeProviderName = "claude"

// ClaudeMaterializer writes tool skills to .pandorx/materialized/claude/
// under the workspace and returns CLI arguments to reference them.
type ClaudeMaterializer struct{}

// Ensure compile-time satisfaction of ProviderMaterializer.
var _ ProviderMaterializer = (*ClaudeMaterializer)(nil)

// Provider returns the stable provider identifier.
func (m *ClaudeMaterializer) Provider() string {
	return claudeProviderName
}

// Materialize writes capability records into claude-specific configuration
// files and returns CLI arguments to reference them.
func (m *ClaudeMaterializer) Materialize(_ context.Context, req MaterializeRequest) (MaterializeResult, error) {
	if req.Records == nil {
		return MaterializeResult{}, nil
	}
	workspace := req.Workspace
	if workspace == "" {
		workspace = "."
	}
	root, err := filepath.Abs(filepath.Join(workspace, ".pandorx", "materialized", claudeProviderName))
	if err != nil {
		return MaterializeResult{}, fmt.Errorf("claude: materialization path: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return MaterializeResult{}, fmt.Errorf("claude: create materialization directory: %w", err)
	}

	var args []string
	for _, skill := range req.Records.Skills {
		dir := filepath.Join(root, "skills", skill.ID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return MaterializeResult{}, fmt.Errorf("claude: create skill %q: %w", skill.ID, err)
		}
		content := fmt.Sprintf("# %s\n\n%s\n\nSource: %s\n", skill.ID, skill.Description, skill.Source)
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o600); err != nil {
			return MaterializeResult{}, fmt.Errorf("claude: write skill %q: %w", skill.ID, err)
		}
		args = append(args, dir)
	}

	if len(req.Records.MCPServers) == 0 {
		if len(args) > 0 {
			args = append([]string{"--add-dir"}, args...)
		}
		return MaterializeResult{Args: args}, nil
	}

	config := struct {
		MCPServers map[string]any `json:"mcpServers"`
	}{MCPServers: make(map[string]any, len(req.Records.MCPServers))}
	for _, server := range req.Records.MCPServers {
		entry := map[string]any{}
		if server.Transport == governance.MCPTransportStdio {
			if len(server.Command) > 0 {
				entry["command"] = server.Command[0]
				srvArgs := append([]string{}, server.Command[1:]...)
				if server.ID == "pandorx" && len(req.Records.ToolAllowlist) > 0 {
					srvArgs = append(srvArgs, "--tool-allowlist="+strings.Join(req.Records.ToolAllowlist, ","))
				}
				if len(srvArgs) > 0 {
					entry["args"] = srvArgs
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
		return MaterializeResult{}, fmt.Errorf("claude: encode MCP config: %w", err)
	}
	if err := os.WriteFile(configPath, append(payload, '\n'), 0o600); err != nil {
		return MaterializeResult{}, fmt.Errorf("claude: write MCP config: %w", err)
	}
	if len(args) > 0 {
		args = append([]string{"--add-dir"}, args...)
	}
	args = append(args, "--mcp-config", configPath)
	return MaterializeResult{Args: args}, nil
}
