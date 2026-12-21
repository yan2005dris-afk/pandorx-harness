package codex

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/provider"
)

// materializedCapabilities holds the CLI flags, ephemeral paths, and cleanup
// hook for a codex capability bundle rendered for a single invocation.
type materializedCapabilities struct {
	Args       []string
	RunDir     string
	ConfigPath string
	Cleanup    func() error
}

// materializeCapabilities writes role skills and MCP server definitions into an
// ephemeral directory under <workspace>/.pandorx/materialized/codex/run-<nonce>
// and returns the corresponding --config key=value override arguments for Codex CLI.
func materializeCapabilities(workspaceDir string, records *provider.CapabilityRecords) (materializedCapabilities, error) {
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

	// Generate config.toml in the ephemeral bundle for auditability, and emit
	// Codex-compatible `--config key=value` overrides (Codex CLI parses -c/--config
	// strictly as dotted TOML key=value overrides, not file paths).
	configPath := filepath.Join(dir, "config.toml")
	payload, err := renderConfigTOML(records)
	if err != nil {
		return fail(err)
	}
	if err := writeFileAtomic(configPath, payload, 0o600); err != nil {
		return fail(err)
	}
	args = append(args, renderConfigOverrideArgs(records)...)

	return materializedCapabilities{
		Args:       args,
		RunDir:     dir,
		ConfigPath: configPath,
		Cleanup:    cleanup,
	}, nil
}

// renderConfigOverrideArgs translates MCP server capability records into
// repeatable `--config <key=value>` flags accepted by Codex CLI.
func renderConfigOverrideArgs(records *provider.CapabilityRecords) []string {
	if records == nil || len(records.MCPServers) == 0 {
		return nil
	}

	byID := make(map[string]capabilities.MCPServer, len(records.MCPServers))
	ids := make([]string, 0, len(records.MCPServers))
	for _, server := range records.MCPServers {
		if strings.TrimSpace(server.ID) == "" {
			continue
		}
		if _, seen := byID[server.ID]; !seen {
			ids = append(ids, server.ID)
		}
		byID[server.ID] = server
	}
	sort.Strings(ids)

	var args []string
	for _, id := range ids {
		server := byID[id]
		prefix := "mcp_servers." + formatTOMLKeySegment(id)

		if server.Transport == capabilities.MCPTransportStdio {
			if len(server.Command) > 0 {
				args = append(args, "--config", fmt.Sprintf("%s.command=%s", prefix, strconv.Quote(server.Command[0])))
				cmdArgs := append([]string(nil), server.Command[1:]...)
				if server.ID == "pandorx" && len(records.ToolAllowlist) > 0 {
					cmdArgs = append(cmdArgs, "--tool-allowlist="+strings.Join(records.ToolAllowlist, ","))
				}
				if len(cmdArgs) > 0 {
					quoted := make([]string, len(cmdArgs))
					for i, a := range cmdArgs {
						quoted[i] = strconv.Quote(a)
					}
					args = append(args, "--config", fmt.Sprintf("%s.args=[%s]", prefix, strings.Join(quoted, ",")))
				}
			}
		} else if server.URL != "" {
			args = append(args, "--config", fmt.Sprintf("%s.url=%s", prefix, strconv.Quote(server.URL)))
		}

		if len(server.EnvRefs) > 0 {
			keys := make([]string, 0, len(server.EnvRefs))
			for key := range server.EnvRefs {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				args = append(args, "--config", fmt.Sprintf("%s.env.%s=%s", prefix, formatTOMLKeySegment(key), strconv.Quote("${"+server.EnvRefs[key]+"}")))
			}
		}
	}

	return args
}

func formatTOMLKeySegment(s string) string {
	if s == "" {
		return `""`
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return strconv.Quote(s)
		}
	}
	return s
}

func randomNonce() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func writeMaterializedSkills(skillsRoot string, skills []capabilities.Skill) error {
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

func readSkillContentOrFallback(skill capabilities.Skill) string {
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

func renderConfigTOML(records *provider.CapabilityRecords) ([]byte, error) {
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

		if server.Transport == capabilities.MCPTransportStdio {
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
