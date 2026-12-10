package junie

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// materializedCapabilities holds the CLI flags and cleanup hook for an
// ephemeral Junie capability bundle rendered for a single invocation.
type materializedCapabilities struct {
	Args    []string
	Cleanup func() error
}

// materializeCapabilities writes role skills and MCP server definitions into an
// ephemeral directory under <workspace>/.pandorx/materialized/junie/run-<nonce>
// and returns the corresponding --skill-location and --mcp-location arguments.
func materializeCapabilities(workspaceDir string, records *run_flow.CapabilityRecords) (materializedCapabilities, error) {
	noop := func() error { return nil }
	if records == nil {
		return materializedCapabilities{Cleanup: noop}, nil
	}
	if strings.TrimSpace(workspaceDir) == "" {
		workspaceDir = "."
	}

	root, err := filepath.Abs(filepath.Join(workspaceDir, ".pandorx", "materialized", ProviderName))
	if err != nil {
		return materializedCapabilities{}, fmt.Errorf("junie: materialization path: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return materializedCapabilities{}, fmt.Errorf("junie: create materialization root: %w", err)
	}

	nonce, err := randomNonce()
	if err != nil {
		return materializedCapabilities{}, fmt.Errorf("junie: generate nonce: %w", err)
	}
	dir := filepath.Join(root, "run-"+nonce)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return materializedCapabilities{}, fmt.Errorf("junie: create run dir: %w", err)
	}

	cleanup := func() error {
		return os.RemoveAll(dir)
	}
	fail := func(err error) (materializedCapabilities, error) {
		_ = cleanup()
		return materializedCapabilities{}, err
	}

	var args []string
	if len(records.Skills) > 0 {
		skillsRoot := filepath.Join(dir, "skills")
		if err := os.MkdirAll(skillsRoot, 0o700); err != nil {
			return fail(fmt.Errorf("junie: create skills dir: %w", err))
		}
		if err := writeMaterializedSkills(skillsRoot, records.Skills); err != nil {
			return fail(err)
		}
		args = append(args, "--skill-location", skillsRoot)
	}

	if len(records.MCPServers) > 0 {
		mcpRoot := filepath.Join(dir, "mcp")
		if err := os.MkdirAll(mcpRoot, 0o700); err != nil {
			return fail(fmt.Errorf("junie: create mcp dir: %w", err))
		}
		payload, err := renderMCPPayload(records)
		if err != nil {
			return fail(err)
		}
		// Write inside <dir>/mcp/mcp.json (passed via --mcp-location <dir>/mcp)
		// and mirror to <dir>/mcp.json for tools inspecting the run root directly.
		if err := os.WriteFile(filepath.Join(mcpRoot, "mcp.json"), payload, 0o600); err != nil {
			return fail(fmt.Errorf("junie: write mcp config: %w", err))
		}
		if err := os.WriteFile(filepath.Join(dir, "mcp.json"), payload, 0o600); err != nil {
			return fail(fmt.Errorf("junie: write mirror mcp config: %w", err))
		}
		args = append(args, "--mcp-location", mcpRoot)
	}

	return materializedCapabilities{
		Args:    args,
		Cleanup: cleanup,
	}, nil
}

func randomNonce() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func writeMaterializedSkills(skillsRoot string, skills []governance.Skill) error {
	for _, skill := range skills {
		dirName, ok := safeSkillDirName(skill.ID)
		if !ok {
			continue
		}
		content := readSkillContentOrFallback(skill)
		targetDir := filepath.Join(skillsRoot, dirName)
		if err := os.MkdirAll(targetDir, 0o700); err != nil {
			return fmt.Errorf("junie: create skill dir %q: %w", skill.ID, err)
		}
		if err := os.WriteFile(filepath.Join(targetDir, "SKILL.md"), []byte(content), 0o600); err != nil {
			return fmt.Errorf("junie: write skill %q: %w", skill.ID, err)
		}
	}
	return nil
}

func safeSkillDirName(id string) (string, bool) {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" || strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, `/\`) {
		return "", false
	}
	return strings.ReplaceAll(trimmed, ":", "-"), true
}

func readSkillContentOrFallback(skill governance.Skill) string {
	if p := expandHome(strings.TrimSpace(skill.Path)); p != "" {
		if data, err := os.ReadFile(p); err == nil {
			return string(data)
		}
	}
	return fmt.Sprintf("# %s\n\n%s\n\nSource: %s\n", skill.ID, skill.Description, skill.Source)
}

func expandHome(path string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, strings.TrimPrefix(path, "~"))
}

func renderMCPPayload(records *run_flow.CapabilityRecords) ([]byte, error) {
	config := struct {
		MCPServers map[string]any `json:"mcpServers"`
	}{
		MCPServers: make(map[string]any, len(records.MCPServers)),
	}
	for _, server := range records.MCPServers {
		entry := map[string]any{}
		if server.Transport == governance.MCPTransportStdio {
			if len(server.Command) > 0 {
				entry["command"] = server.Command[0]
				args := append([]string(nil), server.Command[1:]...)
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
	payload, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("junie: encode MCP config: %w", err)
	}
	return append(payload, '\n'), nil
}
