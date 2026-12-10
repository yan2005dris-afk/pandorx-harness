package opencode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

// materializedCapabilities is the provider-facing result of rendering a
// profile for a single execution. EnvRefs are deliberately represented as
// {env:NAME} references in the generated config; this boundary never reads
// or persists their secret values.
type materializedCapabilities struct {
	// Dir is the materialized configuration directory. It is meant to be
	// used as XDG_CONFIG_HOME for the worker process.
	Dir string
	// Env holds the environment entries the worker process needs on top
	// of the inherited environment. HOME is never modified.
	Env []string
	// Cleanup removes the materialized directory. It is safe to call more
	// than once.
	Cleanup func() error
}

// personaConfigPath resolves the opencode.json of the person, read-only.
// Tests replace it to inject a fixture; the original file is never modified.
var personaConfigPath = defaultPersonaConfigPath

func defaultPersonaConfigPath() string {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "opencode", "opencode.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "opencode", "opencode.json")
}

// setPersonaConfigPath points the permission reader at path and returns a
// function that restores the previous resolver. Used by tests.
func setPersonaConfigPath(path string) func() {
	previous := personaConfigPath
	personaConfigPath = func() string { return path }
	return func() { personaConfigPath = previous }
}

// embeddedPermissionPolicy is the conservative fallback used when the
// person's opencode.json does not exist or cannot be read. It at minimum
// denies the destructive git and permission commands and asks before a
// plain git push. It is never more permissive than a missing policy would
// justify.
var embeddedPermissionPolicy = map[string]any{
	"bash": map[string]string{
		"*":                   "allow",
		"git push":            "ask",
		"git push *":          "ask",
		"git push --force*":   "deny",
		"git push * --force*": "deny",
		"git push -f*":        "deny",
		"git push * -f*":      "deny",
		"git reset --hard*":   "deny",
		"git reset * --hard*": "deny",
		"git clean -f*":       "deny",
		"git clean * -f*":     "deny",
		"chmod -R 777*":       "deny",
		"chown -R *":          "deny",
	},
}

// materializeCapabilities renders the minimal opencode configuration for a
// single execution of the delegated worker. The directory is created under
// <workspace>/.pandorx/materialized/opencode/<unique>/ with 0700
// permissions and is meant to be passed as XDG_CONFIG_HOME. No write path
// leaves that directory.
func materializeCapabilities(workspace string, records *run_flow.CapabilityRecords) (materializedCapabilities, error) {
	if workspace == "" {
		workspace = "."
	}
	root, err := filepath.Abs(filepath.Join(workspace, ".pandorx", "materialized", ProviderName))
	if err != nil {
		return materializedCapabilities{}, fmt.Errorf("opencode: materialization path: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return materializedCapabilities{}, fmt.Errorf("opencode: create materialization directory: %w", err)
	}
	dir, err := os.MkdirTemp(root, "run-")
	if err != nil {
		return materializedCapabilities{}, fmt.Errorf("opencode: create materialized directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		os.RemoveAll(dir)
		return materializedCapabilities{}, fmt.Errorf("opencode: secure materialized directory: %w", err)
	}

	cleanup := func() error { return os.RemoveAll(dir) }

	fail := func(err error) (materializedCapabilities, error) {
		_ = cleanup()
		return materializedCapabilities{}, err
	}

	configDir := filepath.Join(dir, "opencode")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return fail(fmt.Errorf("opencode: create config directory: %w", err))
	}

	if err := materializeSkills(configDir, records.Skills); err != nil {
		return fail(err)
	}

	config, err := renderConfig(records)
	if err != nil {
		return fail(err)
	}
	payload, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fail(fmt.Errorf("opencode: encode generated config: %w", err))
	}
	if err := writeFileAtomic(configDir, "opencode.json", append(payload, '\n'), 0o600); err != nil {
		return fail(fmt.Errorf("opencode: write generated config: %w", err))
	}

	return materializedCapabilities{
		Dir: dir,
		Env: []string{
			"XDG_CONFIG_HOME=" + dir,
			"OPENCODE_DISABLE_CLAUDE_CODE_SKILLS=1",
		},
		Cleanup: cleanup,
	}, nil
}

// writeFileAtomic writes content to a temporary file in dir and renames it
// into place, so a crash mid-write never leaves a partial target file.
func writeFileAtomic(dir, name string, content []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(dir, "."+name+"-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, filepath.Join(dir, name))
}

// materializeSkills copies the real SKILL.md of each role skill into the
// materialized config. Skills without a Path, with an unreadable file, or
// with an ID that would escape the materialized directory are skipped
// without aborting the execution.
func materializeSkills(configDir string, skills []governance.Skill) error {
	for _, skill := range skills {
		source := expandHome(strings.TrimSpace(skill.Path))
		if source == "" {
			continue
		}
		if !safeSkillID(skill.ID) {
			continue
		}
		content, err := os.ReadFile(source)
		if err != nil {
			continue
		}
		dir := filepath.Join(configDir, "skills", skill.ID)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("opencode: create skill %q: %w", skill.ID, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), content, 0o600); err != nil {
			return fmt.Errorf("opencode: copy skill %q: %w", skill.ID, err)
		}
	}
	return nil
}

// expandHome resolves a leading "~" the way the catalog writes it: the
// catalog stores "~/.agents/skills/<id>/SKILL.md", and a path read as it is
// never opens.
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

func safeSkillID(id string) bool {
	if strings.TrimSpace(id) == "" {
		return false
	}
	clean := filepath.Clean(id)
	if clean != id {
		return false
	}
	if filepath.IsAbs(id) || strings.ContainsAny(id, `/\`) || id == ".." {
		return false
	}
	return true
}

// renderConfig builds the generated opencode.json: $schema, the permission
// block (persona policy verbatim, or the embedded conservative fallback) and,
// when the records declare MCP servers, the mcp block with only those
// servers. EnvRefs are written as {env:NAME} references, never resolved.
func renderConfig(records *run_flow.CapabilityRecords) (map[string]any, error) {
	policy, err := permissionPolicy()
	if err != nil {
		return nil, err
	}
	config := map[string]any{
		"$schema":    "https://opencode.ai/config.json",
		"permission": policy,
	}
	if len(records.MCPServers) > 0 {
		mcp := make(map[string]any, len(records.MCPServers))
		for _, server := range records.MCPServers {
			mcp[server.ID] = mcpServerEntry(server, records.ToolAllowlist)
		}
		config["mcp"] = mcp
	}
	return config, nil
}

func mcpServerEntry(server governance.MCPServer, allowlist []string) map[string]any {
	entry := map[string]any{"enabled": true}
	switch server.Transport {
	case governance.MCPTransportStdio:
		entry["type"] = "local"
		command := append([]string{}, server.Command...)
		// The pandorx MCP server enforces the role allowlist from the command
		// line. Hand it the list so a delegated role cannot see vetoed tools.
		if server.ID == "pandorx" && len(allowlist) > 0 {
			command = append(command, "--tool-allowlist="+strings.Join(allowlist, ","))
		}
		entry["command"] = command
	default: // http and sse are both remote in opencode
		entry["type"] = "remote"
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
		// opencode reads the variables of a local server from "environment".
		entry["environment"] = env
	}
	return entry
}

// envReference renders an EnvRef as an {env:NAME} reference. The referenced
// name is the target of an env:// reference when present; otherwise the key
// the server expects. Secret values are never read or written.
func envReference(ref, key string) string {
	name := strings.TrimSpace(ref)
	if i := strings.Index(name, "://"); i >= 0 {
		name = name[i+3:]
	}
	if name == "" {
		name = key
	}
	return "{env:" + name + "}"
}

// permissionPolicy returns the permission block for the generated config.
// The person's own block is copied verbatim (read-only); when it is missing
// or unreadable, the embedded conservative policy is used instead. The
// generated policy is never more permissive than the person's.
func permissionPolicy() (any, error) {
	policy, found, err := personaPermission()
	if err != nil {
		return nil, err
	}
	if found {
		return policy, nil
	}
	return embeddedPermissionPolicy, nil
}

// personaPermission reads the permission block of the person.
//
// A person with no policy (no file, or a file without a permission block)
// has nothing the embedded policy could be looser than, so it is not an
// error. A file that exists but cannot be read or parsed is: the embedded
// policy allows bash by default, and replacing a stricter policy with it
// would silently give the worker more freedom than the person allows.
func personaPermission() (json.RawMessage, bool, error) {
	path := personaConfigPath()
	if strings.TrimSpace(path) == "" {
		return nil, false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, unreadablePolicy(path, err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, false, unreadablePolicy(path, err)
	}
	raw, ok := top["permission"]
	if !ok || len(raw) == 0 {
		return nil, false, nil
	}
	var probe any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, false, unreadablePolicy(path, err)
	}
	return raw, true, nil
}

func unreadablePolicy(path string, cause error) error {
	return fmt.Errorf("opencode: the permission policy in %s cannot be read (%v); "+
		"fix the file (comments are not supported) or remove it: the delegation will not run with a looser policy", path, cause)
}
