package devin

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
// profile. EnvRefs stay references in the generated config: this boundary
// never reads or persists their secret values.
type materializedCapabilities struct {
	// Args stays empty: Devin discovers the bundle from its project config.
	Args []string

	// Cleanup removes the ephemeral projection into .devin; it is idempotent.
	Cleanup func() error
}

// materializeCapabilities renders the skills and MCP servers of a role into
// <workspace>/.pandorx/materialized/devin with 0700 directories and 0600
// files, then projects them where Devin reads project configuration.
//
// Devin loads the same shapes Claude Code uses: SKILL.md directories and an
// mcpServers object. Its project paths are .devin/skills/<id>/SKILL.md and
// .devin/mcp_config.local.json (docs.devin.ai/cli/extensibility and
// .../reference/configuration/read-config-from.md), so the projection is a
// temporary copy removed after the run. It is best effort: if .devin cannot
// be written the run continues. AGENTS.md is read natively by Devin and is
// never written here.
func materializeCapabilities(workspace string, records *run_flow.CapabilityRecords) (materializedCapabilities, error) {
	noop := func() error { return nil }
	if records == nil {
		return materializedCapabilities{Cleanup: noop}, nil
	}
	if workspace == "" {
		workspace = "."
	}
	root, err := filepath.Abs(filepath.Join(workspace, ".pandorx", "materialized", ProviderName))
	if err != nil {
		return materializedCapabilities{}, fmt.Errorf("devin: materialization path: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return materializedCapabilities{}, fmt.Errorf("devin: create materialization directory: %w", err)
	}

	skills, err := writeSkills(root, records.Skills)
	if err != nil {
		return materializedCapabilities{}, err
	}

	hasMCP := len(records.MCPServers) > 0
	if hasMCP {
		if err := writeMCPConfig(root, records); err != nil {
			return materializedCapabilities{}, err
		}
	}

	return materializedCapabilities{
		Cleanup: projectToDevin(workspace, root, skills, hasMCP),
	}, nil
}

// writeSkills writes each skill as skills/<id>/SKILL.md and returns the ids it
// materialized. A skill whose id could escape the bundle is skipped.
func writeSkills(root string, skills []governance.Skill) ([]string, error) {
	written := make([]string, 0, len(skills))
	for _, skill := range skills {
		if !safeSkillID(skill.ID) {
			continue
		}
		dir := filepath.Join(root, "skills", skill.ID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("devin: create skill %q: %w", skill.ID, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(skillContent(skill)), 0o600); err != nil {
			return nil, fmt.Errorf("devin: write skill %q: %w", skill.ID, err)
		}
		written = append(written, skill.ID)
	}
	return written, nil
}

// skillContent returns the real SKILL.md of the skill when its catalog path is
// readable, and a minimal document otherwise. A skill that comes from a
// package the person has not installed still materializes as a description.
func skillContent(skill governance.Skill) string {
	if path := expandHome(strings.TrimSpace(skill.Path)); path != "" {
		if data, err := os.ReadFile(path); err == nil {
			return string(data)
		}
	}
	return fmt.Sprintf("# %s\n\n%s\n\nSource: %s\n", skill.ID, skill.Description, skill.Source)
}

// writeMCPConfig writes mcp.json in the mcpServers shape both Claude Code and
// Devin read. EnvRefs become ${env:NAME} references (Devin's documented
// expansion syntax) and are never resolved here.
func writeMCPConfig(root string, records *run_flow.CapabilityRecords) error {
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
				env[key] = envReference(server.EnvRefs[key], key)
			}
			entry["env"] = env
		}
		config.MCPServers[server.ID] = entry
	}
	payload, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("devin: encode MCP config: %w", err)
	}
	path := filepath.Join(root, "mcp.json")
	if err := os.WriteFile(path, append(payload, '\n'), 0o600); err != nil {
		return fmt.Errorf("devin: write MCP config: %w", err)
	}
	return nil
}

// envReference renders an EnvRef as the ${env:NAME} reference Devin expands.
// "env://TOKEN" and "TOKEN" both name TOKEN; an unnamed reference falls back to
// the key the server expects. The referenced value is never read.
func envReference(ref, key string) string {
	name := strings.TrimSpace(ref)
	name = strings.TrimPrefix(name, "env://")
	if name == "" {
		name = key
	}
	return "${env:" + name + "}"
}

// projectToDevin copies the bundle into Devin's project discovery paths and
// returns a cleanup that removes only what it created. Existing project
// configuration is never overwritten: a target that is already there is left
// alone. Errors degrade to a no-op projection because the CLI can run without
// these capabilities.
func projectToDevin(workspace, root string, skills []string, hasMCP bool) func() error {
	noop := func() error { return nil }
	if len(skills) == 0 && !hasMCP {
		return noop
	}
	projectDir := filepath.Join(workspace, ".devin")
	createdDirs, err := ensureDir(projectDir)
	if err != nil {
		return noop
	}
	var createdTargets []string

	if len(skills) > 0 {
		skillsDir := filepath.Join(projectDir, "skills")
		dirs, err := ensureDir(skillsDir)
		if err == nil {
			createdDirs = append(createdDirs, dirs...)
			for _, id := range skills {
				target := filepath.Join(skillsDir, id)
				if _, err := os.Lstat(target); err == nil {
					continue
				}
				if err := copyFile(filepath.Join(root, "skills", id, "SKILL.md"), filepath.Join(target, "SKILL.md")); err != nil {
					_ = os.RemoveAll(target)
					continue
				}
				createdTargets = append(createdTargets, target)
			}
		}
	}

	if hasMCP {
		target := filepath.Join(projectDir, "mcp_config.local.json")
		if _, err := os.Lstat(target); err != nil {
			if err := copyFile(filepath.Join(root, "mcp.json"), target); err == nil {
				createdTargets = append(createdTargets, target)
			}
		}
	}

	return func() error {
		for _, target := range createdTargets {
			if err := os.RemoveAll(target); err != nil {
				return err
			}
		}
		// Deepest first, and only when empty: a directory that Devin filled
		// during the run stays where it is.
		sort.Slice(createdDirs, func(i, j int) bool { return len(createdDirs[i]) > len(createdDirs[j]) })
		for _, dir := range createdDirs {
			_ = os.Remove(dir)
		}
		return nil
	}
}

// ensureDir creates path with 0700 permissions and returns the directories it
// had to create, leaf first.
func ensureDir(path string) ([]string, error) {
	var missing []string
	for current := path; ; current = filepath.Dir(current) {
		if _, err := os.Stat(current); err == nil {
			break
		}
		missing = append(missing, current)
		if parent := filepath.Dir(current); parent == current {
			break
		}
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, err
	}
	return missing, nil
}

// copyFile copies src to dst with 0600 permissions, creating dst's parent.
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(dst, 0o600)
}

// expandHome resolves a leading "~" the way the catalog writes it.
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

// safeSkillID reports whether id is a single path element that stays inside
// the materialized skills directory.
func safeSkillID(id string) bool {
	if strings.TrimSpace(id) == "" {
		return false
	}
	clean := filepath.Clean(id)
	if clean != id {
		return false
	}
	if filepath.IsAbs(id) || strings.ContainsAny(id, `/\`) || id == "." || id == ".." {
		return false
	}
	return true
}
