package apply_skills

// mcpFormat is the format in which an MCP server is published to an agent.
// Each value identifies the schema the agent expects.
type mcpFormat string

const (
	// mcpFormatJSONServers is the JSON format with key "mcpServers",
	// where command is a string and type is a discriminant (e.g. "stdio").
	mcpFormatJSONServers mcpFormat = "mcpServers"
	// mcpFormatJSONMCP is the JSON format with key "mcp", where command
	// is an array and type is "local" or "remote" (e.g. OpenCode).
	mcpFormatJSONMCP mcpFormat = "mcp"
	// mcpFormatCodexTOML is the TOML format with section "[mcp_servers.<id>]"
	// (e.g. Codex).
	mcpFormatCodexTOML mcpFormat = "codexTOML"
)

// String returns the string representation of the format.
func (f mcpFormat) String() string {
	return string(f)
}
