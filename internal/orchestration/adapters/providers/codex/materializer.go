package codex

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// materializedCapabilities holds the CLI flags and cleanup hook for an
// ephemeral codex capability bundle rendered for a single invocation.
type materializedCapabilities struct {
	Args    []string
	Cleanup func() error
}

// materializeCapabilities writes role skills and MCP server definitions into an
// ephemeral directory under <workspace>/.pandorx/materialized/codex/run-<nonce>
// and returns the corresponding --config argument pointing to config.toml.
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
		return materializedCapabilities{}, fmt.Errorf("codex: materialization path: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return materializedCapabilities{}, fmt.Errorf("codex: create materialization root: %w", err)
	}

	nonce, err := randomNonce()
	if err != nil {
		return materializedCapabilities{}, fmt.Errorf("codex: generate nonce: %w", err)
	}
	dir := filepath.Join(root, "run-"+nonce)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return materializedCapabilities{}, fmt.Errorf("codex: create run dir: %w", err)
	}

	cleanup := func() error {
		return os.RemoveAll(dir)
	}
	fail := func(err error) (materializedCapabilities, error) {
		_ = cleanup()
		return materializedCapabilities{}, err
	}

	var args []string

	// Write skills as instructions in the ephemeral directory
	if len(records.Skills) > 0 {
		skillsRoot := filepath.Join(dir, "skills")
		if err := os.MkdirAll(skillsRoot, 0o700); err != nil {
			return fail(fmt.Errorf("codex: create skills dir: %w", err))
		}
		if err := writeMaterializedSkills(skillsRoot, records.Skills); err != nil {
			return fail(err)
		}
	}

	// Generate config.toml with MCP servers and aggregated instructions
	configPath := filepath.Join(dir, "config.toml")
	payload, err := renderConfigTOML(records)
	if err != nil {
		return fail(err)
	}
	if err := writeFileAtomic(configPath, payload, 0o600); err != nil {
		return fail(err)
	}
	args = append(args, "--config", configPath)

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
			return fmt.Errorf("codex: create skill dir %q: %w", skill.ID, err)
		}
		if err := writeFileAtomic(filepath.Join(targetDir, "SKILL.md"), []byte(content), 0o600); err != nil {
			return fmt.Errorf("codex: write skill %q: %w", skill.ID, err)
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

func renderConfigTOML(records *run_flow.CapabilityRecords) ([]byte, error) {
	var buf strings.Builder
	buf.WriteString("[mcp_servers]\n")

	// Collect and sort server IDs for deterministic output
	ids := make([]string, 0, len(records.MCPServers))
	for _, server := range records.MCPServers {
		ids = append(ids, server.ID)
	}
	sort.Strings(ids)

	for _, id := range ids {
		server := records.MCPServers[0]
		for _, s := range records.MCPServers {
			if s.ID == id {
				server = s
				break
			}
		}
		fmt.Fprintf(&buf, "\n[mcp_servers.%s]\n", id)
		fmt.Fprintf(&buf, "transport = %q\n", server.Transport)

		if server.Transport == governance.MCPTransportStdio {
			if len(server.Command) > 0 {
				fmt.Fprintf(&buf, "command = %q\n", server.Command[0])
				args := append([]string(nil), server.Command[1:]...)
				if server.ID == "pandorx" && len(records.ToolAllowlist) > 0 {
					args = append(args, "--tool-allowlist="+strings.Join(records.ToolAllowlist, ","))
				}
				if len(args) > 0 {
					buf.WriteString("args = [\n")
					for _, a := range args {
						fmt.Fprintf(&buf, "  %q,\n", a)
					}
					buf.WriteString("]\n")
				}
			}
		} else {
			if server.URL != "" {
				fmt.Fprintf(&buf, "url = %q\n", server.URL)
			}
		}

		if len(server.EnvRefs) > 0 {
			buf.WriteString("[mcp_servers." + id + ".env]\n")
			keys := make([]string, 0, len(server.EnvRefs))
			for key := range server.EnvRefs {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				fmt.Fprintf(&buf, "%s = ${%s}\n", key, server.EnvRefs[key])
			}
		}
	}
	return []byte(buf.String()), nil
}

// writeFileAtomic writes data to path using a temporary file and rename
// to guarantee the target is never partially written.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("codex: create temp file: %w", err)
	}
	tmpName := tmp.Name()
	remove := func() {
		os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		remove()
		return fmt.Errorf("codex: write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		remove()
		return fmt.Errorf("codex: close temp file: %w", err)
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		remove()
		return fmt.Errorf("codex: chmod temp file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		remove()
		return fmt.Errorf("codex: rename temp file: %w", err)
	}
	return nil
}
