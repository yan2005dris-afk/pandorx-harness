package domain

import (
	"path/filepath"
	"strings"
)

// LocationSpec declares a configuration location in the registry, before
// the home and project directories are known.
//
// Path accepts two placeholders: a leading "~" for the user home directory
// and a leading "{project}" for the workspace being inspected.
type LocationSpec struct {
	Path     string
	Kind     LocationKind
	Writable bool
	Purpose  string
}

// RootSpec declares the directory an agent keeps its configuration in, and
// the environment variable that can relocate that directory.
//
// An agent whose CLI reads its configuration from a directory the user can
// move declares the variable here. Without it, a machine that relocates the
// root would report every location as absent, which is a false negative
// about where the agent actually keeps its configuration.
type RootSpec struct {
	// Default is the configuration root, before the home directory is
	// known. It accepts the same placeholders a LocationSpec path does.
	Default string
	// EnvVar is the environment variable that relocates the root. It is
	// empty for an agent whose root never moves.
	EnvVar string
}

// Descriptor describes one supported external agent.
type Descriptor struct {
	ID          AgentID
	DisplayName string
	Binaries    []string
	// Root is where the agent keeps its configuration.
	Root      RootSpec
	Locations []LocationSpec
}

// Registry returns the descriptors of every supported external agent.
//
// The registry is a closed list. An agent earns a place here when pandorx
// knows its real configuration contract, taken from the agent's own
// documentation, not because some executable with a similar name exists on
// the machine.
//
// The configuration locations are taken from each project's own documentation:
//
//   - Claude Code: ~/.claude/settings.json, and .claude/settings.json plus
//     .claude/settings.local.json inside a project. CLAUDE_CONFIG_DIR
//     relocates the whole ~/.claude directory.
//   - Codex: ~/.codex/config.toml, and .codex/config.toml in a project.
//     CODEX_HOME relocates the whole ~/.codex directory.
//   - Antigravity: ~/.gemini/antigravity-cli/settings.json, the global MCP
//     file at ~/.gemini/config/mcp_config.json, the global skills index at
//     ~/.gemini/config/skills.json, and the workspace MCP file at
//     .agents/mcp_config.json.
//   - MiniMax Code: ~/.minimax/config.yaml, the user MCP file at
//     ~/.minimax/mcp.json, and the workspace MCP file at .mcp.json.
//     MINIMAX_DATA_DIR relocates the whole ~/.minimax directory.
//
// Locations that hold credentials or session state are listed so the user can
// see them, but they are never marked writable. MiniMax Code is the case
// where that rule costs something: its ~/.minimax/config.yaml carries the
// provider API key next to the default model, so the file that holds the
// preferences is also the file that holds a credential.
func Registry() []Descriptor {
	return []Descriptor{
		{
			ID:          AgentClaude,
			DisplayName: "Claude Code",
			Binaries:    []string{"claude"},
			Root: RootSpec{
				Default: "~/.claude",
				EnvVar:  "CLAUDE_CONFIG_DIR",
			},
			Locations: []LocationSpec{
				{Path: "~/.claude/settings.json", Kind: LocationConfig, Writable: true, Purpose: "user settings, permissions and hooks"},
				{Path: "{project}/.claude/settings.json", Kind: LocationConfig, Writable: true, Purpose: "project settings, committed to the repository"},
				{Path: "{project}/.claude/settings.local.json", Kind: LocationConfig, Writable: true, Purpose: "project-local settings, kept out of git"},
				{Path: "{project}/.mcp.json", Kind: LocationConfig, Writable: true, Purpose: "project MCP servers, shared with the team"},
				{Path: "{project}/CLAUDE.md", Kind: LocationConfig, Writable: true, Purpose: "project instructions loaded every session"},
				{Path: "{project}/.claude/CLAUDE.md", Kind: LocationConfig, Writable: true, Purpose: "project instructions, alternative location inside .claude"},
				{Path: "~/.claude/CLAUDE.md", Kind: LocationConfig, Writable: true, Purpose: "user instructions loaded in every project"},
				{Path: "~/.claude/keybindings.json", Kind: LocationConfig, Writable: true, Purpose: "custom keybindings"},
				{Path: "~/.claude/skills", Kind: LocationDirectory, Writable: true, Purpose: "personal skills"},
				{Path: "~/.claude/agents", Kind: LocationDirectory, Writable: true, Purpose: "personal subagent definitions"},
				{Path: "~/.claude/commands", Kind: LocationDirectory, Writable: true, Purpose: "personal slash commands"},
				{Path: "~/.claude/hooks", Kind: LocationDirectory, Writable: true, Purpose: "hook scripts"},
				{Path: "~/.claude/plugins", Kind: LocationDirectory, Writable: true, Purpose: "installed plugins"},
				{Path: "~/.claude/rules", Kind: LocationDirectory, Writable: true, Purpose: "user rules that apply to every project"},
				{Path: "~/.claude/output-styles", Kind: LocationDirectory, Writable: true, Purpose: "custom output styles"},
				{Path: "~/.claude/themes", Kind: LocationDirectory, Writable: true, Purpose: "custom color themes"},
				{Path: "~/.claude/workflows", Kind: LocationDirectory, Writable: true, Purpose: "dynamic workflow scripts"},
				{Path: "~/.claude/agent-memory", Kind: LocationDirectory, Writable: true, Purpose: "subagent persistent memory, scope user"},
				{Path: "{project}/.claude/skills", Kind: LocationDirectory, Writable: true, Purpose: "project skills"},
				{Path: "{project}/.claude/agents", Kind: LocationDirectory, Writable: true, Purpose: "project subagent definitions"},
				{Path: "{project}/.claude/commands", Kind: LocationDirectory, Writable: true, Purpose: "project slash commands"},
				{Path: "{project}/.claude/rules", Kind: LocationDirectory, Writable: true, Purpose: "project rules, optionally scoped by file path"},
				{Path: "{project}/.claude/output-styles", Kind: LocationDirectory, Writable: true, Purpose: "project output styles"},
				{Path: "{project}/.claude/workflows", Kind: LocationDirectory, Writable: true, Purpose: "project dynamic workflow scripts"},
				{Path: "{project}/.claude/agent-memory", Kind: LocationDirectory, Writable: true, Purpose: "subagent persistent memory, scope project"},
				{Path: "~/.claude.json", Kind: LocationState, Writable: false, Purpose: "sign-in session, MCP servers, per-project trust decisions and global config keys (read only)"},
				{Path: "~/.config/Claude/claude_desktop_config.json", Kind: LocationConfig, Writable: true, Purpose: "Claude Desktop application MCP servers"},
				{Path: "~/.claude/.credentials.json", Kind: LocationState, Writable: false, Purpose: "credentials for the Claude API (read only)"},
				{Path: "~/.claude/projects", Kind: LocationState, Writable: false, Purpose: "session transcripts and auto memory per project (read only)"},
			},
		},
		{
			ID:          AgentCodex,
			DisplayName: "Codex",
			Binaries:    []string{"codex"},
			Root: RootSpec{
				Default: "~/.codex",
				EnvVar:  "CODEX_HOME",
			},
			Locations: []LocationSpec{
				{Path: "~/.codex/config.toml", Kind: LocationConfig, Writable: true, Purpose: "user configuration: model, sandbox, approval policy, MCP servers and features"},
				{Path: "{project}/.codex/config.toml", Kind: LocationConfig, Writable: true, Purpose: "project configuration, loaded only in a trusted project"},
				{Path: "~/.codex/AGENTS.md", Kind: LocationConfig, Writable: true, Purpose: "global agent instructions"},
				{Path: "{project}/AGENTS.md", Kind: LocationConfig, Writable: true, Purpose: "project agent instructions"},
				{Path: "~/.codex/agents", Kind: LocationDirectory, Writable: true, Purpose: "personal custom agents, one TOML file each"},
				{Path: "{project}/.codex/agents", Kind: LocationDirectory, Writable: true, Purpose: "project custom agents, one TOML file each"},
				{Path: "~/.codex/skills", Kind: LocationDirectory, Writable: true, Purpose: "skills, the location the Codex runtime writes to under $CODEX_HOME"},
				{Path: "~/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "user skills, the documented USER skill scope"},
				{Path: "{project}/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "repository skills, scanned from the working directory up to the repository root"},
				{Path: "~/.codex/rules", Kind: LocationDirectory, Writable: true, Purpose: "exec-policy rules controlling commands run outside the sandbox"},
				{Path: "{project}/.codex/rules", Kind: LocationDirectory, Writable: true, Purpose: "project rules, loaded only in a trusted project"},
				{Path: "~/.codex/plugins", Kind: LocationDirectory, Writable: true, Purpose: "plugins and their plugin cache"},
				{Path: "~/.codex/hooks.json", Kind: LocationConfig, Writable: true, Purpose: "lifecycle hooks"},
				{Path: "{project}/.codex/hooks.json", Kind: LocationConfig, Writable: true, Purpose: "project lifecycle hooks, loaded only in a trusted project"},
				{Path: "~/.codex/auth.json", Kind: LocationState, Writable: false, Purpose: "authentication tokens (read only)"},
				{Path: "~/.codex/history.jsonl", Kind: LocationState, Writable: false, Purpose: "prompt history (read only)"},
				{Path: "~/.codex/sessions", Kind: LocationState, Writable: false, Purpose: "conversation sessions (read only)"},
				{Path: "~/.codex/models_cache.json", Kind: LocationState, Writable: false, Purpose: "cached model catalog (read only)"},
			},
		},
		{
			ID:          AgentAntigravity,
			DisplayName: "Antigravity",
			Binaries:    []string{"agy"},
			Root: RootSpec{
				Default: "~/.gemini/antigravity-cli",
			},
			Locations: []LocationSpec{
				{Path: "~/.gemini/antigravity-cli/settings.json", Kind: LocationConfig, Writable: true, Purpose: "user settings, stored sparsely: only values that differ from the defaults"},
				{Path: "~/.gemini/antigravity-cli/keybindings.json", Kind: LocationConfig, Writable: true, Purpose: "custom keybindings"},
				{Path: "~/.gemini/antigravity-cli/hooks.json", Kind: LocationConfig, Writable: true, Purpose: "event hooks"},
				{Path: "~/.gemini/antigravity-cli/plugins", Kind: LocationDirectory, Writable: true, Purpose: "plugins bundling skills, agents, rules, hooks and MCP servers"},
				{Path: "~/.gemini/antigravity-cli/mcp_config.json", Kind: LocationConfig, Writable: true, Purpose: "CLI-scoped MCP server definitions"},
				{Path: "~/.gemini/config/mcp_config.json", Kind: LocationConfig, Writable: true, Purpose: "global MCP server definitions, shared with the Gemini CLI"},
				{Path: "~/.gemini/config/skills", Kind: LocationDirectory, Writable: true, Purpose: "global skills, shared with the Gemini CLI"},
				{Path: "~/.gemini/config/skills.json", Kind: LocationConfig, Writable: true, Purpose: "global skills index: the entries that point at the directories Antigravity scans"},
				{Path: "~/.gemini/config/plugins", Kind: LocationDirectory, Writable: true, Purpose: "global plugins, shared with the Gemini CLI"},
				{Path: "~/.gemini/config/hooks.json", Kind: LocationConfig, Writable: true, Purpose: "global event hooks, shared with the Gemini CLI"},
				{Path: "{project}/.agents/mcp_config.json", Kind: LocationConfig, Writable: true, Purpose: "workspace MCP server definitions"},
				{Path: "{project}/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "workspace skills"},
				{Path: "{project}/.agents/agents", Kind: LocationDirectory, Writable: true, Purpose: "workspace subagent definitions"},
				{Path: "{project}/.agents/rules", Kind: LocationDirectory, Writable: true, Purpose: "workspace instruction rules"},
				{Path: "{project}/.agents/hooks.json", Kind: LocationConfig, Writable: true, Purpose: "workspace event hooks"},
				{Path: "{project}/.agents/plugins", Kind: LocationDirectory, Writable: true, Purpose: "workspace plugins"},
				{Path: "~/.gemini/antigravity-cli/history.jsonl", Kind: LocationState, Writable: false, Purpose: "prompt history (read only)"},
				{Path: "~/.gemini/antigravity-ide", Kind: LocationState, Writable: false, Purpose: "IDE local data: artifacts, knowledge items and configuration (read only)"},
			},
		},
		{
			ID:          AgentMCode,
			DisplayName: "MiniMax Code",
			Binaries:    []string{"mcode"},
			Root: RootSpec{
				Default: "~/.minimax",
				EnvVar:  "MINIMAX_DATA_DIR",
			},
			Locations: []LocationSpec{
				{Path: "~/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "shared user skills, the scope mcode reads besides its own"},
				{Path: "~/.minimax/mcp.json", Kind: LocationConfig, Writable: true, Purpose: "user scope MCP server definitions"},
				{Path: "~/.minimax/skills", Kind: LocationDirectory, Writable: true, Purpose: "user scope skills"},
				{Path: "~/.minimax/agents", Kind: LocationDirectory, Writable: true, Purpose: "user defined subagents"},
				{Path: "~/.minimax/plugins", Kind: LocationDirectory, Writable: true, Purpose: "plugins bundling skills, agents, rules, hooks and MCP servers"},
				{Path: "{project}/.mcp.json", Kind: LocationConfig, Writable: true, Purpose: "project MCP server definitions, loaded from the session workspace"},
				{Path: "{project}/.minimax/skills", Kind: LocationDirectory, Writable: true, Purpose: "project skills, mcode scope"},
				{Path: "{project}/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "project skills, shared .agents scope"},
				{Path: "{project}/AGENTS.md", Kind: LocationConfig, Writable: true, Purpose: "project instructions loaded every session"},
				{Path: "~/.minimax/config.yaml", Kind: LocationState, Writable: false, Purpose: "user configuration: default model, providers and API keys (read only)"},
				{Path: "~/.minimax/permission.json", Kind: LocationConfig, Writable: false, Purpose: "agent permission policy: allow, deny and ask"},
				{Path: "~/.minimax/preferences/mcode-region.json", Kind: LocationConfig, Writable: false, Purpose: "region of the account"},
				{Path: "~/.minimax/integrations", Kind: LocationDirectory, Writable: false, Purpose: "connected apps and connectors of the account"},
				{Path: "~/.minimax/.builtin-skills", Kind: LocationDirectory, Writable: false, Purpose: "skills shipped by mcode itself"},
				{Path: "~/.minimax/auth", Kind: LocationState, Writable: false, Purpose: "account credentials and tokens (read only)"},
				{Path: "~/.minimax/v2", Kind: LocationState, Writable: false, Purpose: "runtime state: sessions, SQLite, drafts and plugin cache (read only)"},
				{Path: "~/.minimax/background-tasks", Kind: LocationState, Writable: false, Purpose: "background task records (read only)"},
				{Path: "~/.minimax/cache", Kind: LocationState, Writable: false, Purpose: "cached model catalog (read only)"},
			},
		},
		{
			ID:          AgentOpenCode,
			DisplayName: "OpenCode",
			Binaries:    []string{"opencode"},
			Root: RootSpec{
				Default: "~/.config/opencode",
				EnvVar:  "OPENCODE_CONFIG_DIR",
			},
			Locations: []LocationSpec{
				{Path: "~/.config/opencode/opencode.json", Kind: LocationConfig, Writable: true, Purpose: "user configuration: models, providers, MCP servers and permissions"},
				{Path: "~/.config/opencode/tui.json", Kind: LocationConfig, Writable: true, Purpose: "TUI theme and keybinding preferences"},
				{Path: "~/.config/opencode/skills", Kind: LocationDirectory, Writable: true, Purpose: "user skills"},
				{Path: "~/.config/opencode/agents", Kind: LocationDirectory, Writable: true, Purpose: "user custom agents"},
				{Path: "~/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "shared user skills scope"},
				{Path: "{project}/opencode.json", Kind: LocationConfig, Writable: true, Purpose: "project configuration"},
				{Path: "{project}/.opencode/skills", Kind: LocationDirectory, Writable: true, Purpose: "project skills, OpenCode scope"},
				{Path: "{project}/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "project skills, shared .agents scope"},
				{Path: "{project}/AGENTS.md", Kind: LocationConfig, Writable: true, Purpose: "project agent instructions"},
			},
		},
		{
			ID:          AgentJunie,
			DisplayName: "JetBrains Junie",
			Binaries:    []string{"junie"},
			Root: RootSpec{
				Default: "~/.junie",
				EnvVar:  "JUNIE_HOME",
			},
			Locations: []LocationSpec{
				{Path: "~/.junie/config.json", Kind: LocationConfig, Writable: true, Purpose: "user configuration: default model and effort"},
				{Path: "{project}/.junie/config.json", Kind: LocationConfig, Writable: true, Purpose: "project configuration: model and effort"},
				{Path: "~/.junie/mcp/mcp.json", Kind: LocationConfig, Writable: true, Purpose: "user MCP server definitions"},
				{Path: "{project}/.junie/mcp/mcp.json", Kind: LocationConfig, Writable: true, Purpose: "project MCP server definitions"},
				{Path: "~/.junie/skills", Kind: LocationDirectory, Writable: true, Purpose: "user skills"},
				{Path: "{project}/.junie/skills", Kind: LocationDirectory, Writable: true, Purpose: "project skills, Junie scope"},
				{Path: "~/.junie/agents", Kind: LocationDirectory, Writable: true, Purpose: "user custom agents"},
				{Path: "{project}/.junie/agents", Kind: LocationDirectory, Writable: true, Purpose: "project custom agents"},
				{Path: "~/.junie/commands", Kind: LocationDirectory, Writable: true, Purpose: "user slash commands"},
				{Path: "{project}/.junie/commands", Kind: LocationDirectory, Writable: true, Purpose: "project slash commands"},
				{Path: "~/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "shared user skills scope"},
				{Path: "{project}/.agents/skills", Kind: LocationDirectory, Writable: true, Purpose: "project skills, shared .agents scope"},
				{Path: "{project}/.junie/guidelines.md", Kind: LocationConfig, Writable: true, Purpose: "project instructions and guidelines for Junie"},
				{Path: "{project}/AGENTS.md", Kind: LocationConfig, Writable: true, Purpose: "project agent instructions"},
				{Path: "~/.junie/allowlist.json", Kind: LocationState, Writable: false, Purpose: "action allowlist rules (read only)"},
				{Path: "~/.junie/sandbox.json", Kind: LocationState, Writable: false, Purpose: "sandbox configuration (read only)"},
				{Path: "~/.junie/logs", Kind: LocationState, Writable: false, Purpose: "execution and upgrade logs (read only)"},
			},
		},
	}
}

// ResolvedLocation is one location of an agent with its path already
// resolved.
type ResolvedLocation struct {
	Path     string
	Kind     LocationKind
	Writable bool
	Purpose  string
}

// ResolveLocations returns the locations of an agent with the home and the
// project directory known, and the relocation variable applied.
//
// The detection and the apply need the same paths: the detection reports
// them and the apply writes in them. Two implementations of the same
// resolution are two chances to write where the agent never reads.
func ResolveLocations(d Descriptor, home, project, envValue string) []ResolvedLocation {
	defaultRoot := resolvePath(d.Root.Default, home, project)
	effectiveRoot := ResolveRoot(d.Root, home, envValue)

	out := make([]ResolvedLocation, 0, len(d.Locations))
	for _, spec := range d.Locations {
		path := resolvePath(spec.Path, home, project)
		path = relocateUnder(path, defaultRoot, effectiveRoot)
		out = append(out, ResolvedLocation{
			Path:     path,
			Kind:     spec.Kind,
			Writable: spec.Writable,
			Purpose:  spec.Purpose,
		})
	}
	return out
}

// ResolveRoot returns the directory an agent keeps its configuration in,
// given the value of its relocation variable.
//
// The apply needs the same root the detection reports: a machine that moves
// ~/.claude somewhere else has its skills somewhere else too, and a path
// computed from the default would write into a directory the agent never
// reads. The value of the variable is passed in so the caller keeps the
// decision of where the environment comes from.
func ResolveRoot(spec RootSpec, home, envValue string) string {
	defaultRoot := resolvePath(spec.Default, home, "")
	if strings.TrimSpace(envValue) == "" {
		return defaultRoot
	}
	return expandHome(strings.TrimSpace(envValue), home)
}

// relocateUnder rewrites a resolved path that lives under the agent's
// default configuration root so it lives under the effective root instead.
//
// The match is on a path boundary, not on a string prefix: a sibling file
// such as ~/.claude.json stays put when ~/.claude is relocated, because it
// is not under that directory. A relocated agent keeps its credential files
// with the rest of its configuration, and its session state with it.
func relocateUnder(path, defaultRoot, effectiveRoot string) string {
	if defaultRoot == "" || effectiveRoot == "" || defaultRoot == effectiveRoot {
		return path
	}

	if path == defaultRoot {
		return effectiveRoot
	}
	prefix := defaultRoot + string(filepath.Separator)
	if !strings.HasPrefix(path, prefix) {
		return path
	}
	// Join rather than concatenate: a root that is itself a separator, such
	// as "/", would otherwise produce a doubled separator in every derived
	// path.
	return filepath.Join(effectiveRoot, path[len(defaultRoot):])
}

// expandHome resolves a leading "~" in a path that came from the
// environment. A configuration root given as a bare "~" is a path the agent
// would resolve the same way.
//
// The result is cleaned, so a root given with a trailing separator does not
// produce a doubled separator in every path derived from it.
func expandHome(path, home string) string {
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(home, path[2:])
	}
	return filepath.Clean(path)
}

// resolvePath expands the "~" and "{project}" placeholders in a location path.
func resolvePath(spec, home, project string) string {
	switch {
	case spec == "~":
		return home
	case strings.HasPrefix(spec, "~/"):
		return filepath.Join(home, strings.TrimPrefix(spec, "~/"))
	case spec == "{project}":
		return project
	case strings.HasPrefix(spec, "{project}/"):
		return filepath.Join(project, strings.TrimPrefix(spec, "{project}/"))
	default:
		return spec
	}
}
