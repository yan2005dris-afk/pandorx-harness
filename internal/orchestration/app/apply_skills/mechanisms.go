package apply_skills

import (
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
)

// mechanism is how an agent finds a skill that pandorx published.
//
// The mechanism is the strongest one the runtime supports: an agent that
// scans the shared layer reads the canonical file directly, an agent that
// insists on its own prefix gets a link, and an agent that has an index
// gets an entry.
//
// The table says the mechanism and where it lives. It does not say what is
// allowed to be written: every destination is checked against the registry
// of the agent before a byte is written, so a table that goes stale stops
// the apply instead of sending it somewhere the agent never reads.
type mechanism struct {
	// kind is the mechanism: native, symlink or index.
	kind string

	// skillsDir is the directory of the agent that holds its skills,
	// relative to the configuration root of the agent. It is empty for an
	// agent that reads the shared canonical layer.
	skillsDir string

	// indexFile is the file of the index, relative to the home of the
	// machine. It is empty for every mechanism that is not an index.
	indexFile string

	// mcpConfigFile is the MCP config file, relative to the home of the
	// machine.
	mcpConfigFile string

	// mcpProjectConfigFile is the MCP config file of the agent inside the
	// project, relative to the root of the project. It is empty for an
	// agent that has no file of its own in the project.
	//
	// The file of the project is the one the client reads with the context
	// of the project: an agent that starts the server from it starts it
	// with the working directory of the project.
	mcpProjectConfigFile string

	// mcpFormat is the format the agent expects for its MCP config file.
	mcpFormat mcpFormat
}

// mechanisms says how each agent finds a skill that pandorx published.
//
// The four agents of the registry fall in three shapes:
//
//   - Codex and MiniMax Code read ~/.agents/skills natively, so the
//     canonical file is the destination and there is nothing to write
//     besides the canonical itself.
//   - Claude Code insists on the .claude/ prefix and has no index, so it
//     gets a link to the canonical directory.
//   - Antigravity has an index: ~/.gemini/config/skills.json, whose
//     entries name the directories it scans.
var mechanisms = map[agents.AgentID]mechanism{
	agents.AgentClaude: {
		kind:                 agents.PublishedSymlink,
		skillsDir:            "skills",
		mcpConfigFile:        ".claude.json",
		mcpProjectConfigFile: ".mcp.json",
		mcpFormat:            mcpFormatJSONServers,
	},
	agents.AgentCodex: {
		kind:                 agents.PublishedNative,
		mcpConfigFile:        ".codex/config.toml",
		mcpProjectConfigFile: ".codex/config.toml",
		mcpFormat:            mcpFormatCodexTOML,
	},
	agents.AgentAntigravity: {
		kind:          agents.PublishedIndex,
		indexFile:     ".gemini/config/skills.json",
		mcpConfigFile: ".gemini/config/mcp_config.json",
		// Antigravity uses JSON mcpServers format, same as Claude
		mcpFormat: mcpFormatJSONServers,
	},
	agents.AgentMCode: {
		kind:                 agents.PublishedNative,
		mcpConfigFile:        ".minimax/mcp.json",
		mcpProjectConfigFile: ".mcp.json",
		mcpFormat:            mcpFormatJSONServers,
	},
	agents.AgentOpenCode: {
		kind:                 agents.PublishedSymlink,
		skillsDir:            "skills",
		mcpConfigFile:        ".config/opencode/opencode.json",
		mcpProjectConfigFile: "opencode.json",
		mcpFormat:            mcpFormatJSONMCP,
	},
	agents.AgentJunie: {
		kind:                 agents.PublishedSymlink,
		skillsDir:            "skills",
		mcpConfigFile:        ".junie/mcp/mcp.json",
		mcpProjectConfigFile: ".junie/mcp/mcp.json",
		mcpFormat:            mcpFormatJSONServers,
	},
}
