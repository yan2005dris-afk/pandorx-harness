// Package domain holds the pure types and invariants of the
// governance context: Config, RoleAssignments, ModelCatalogEntry,
// Skill, MCPServer, AgentProfile, and the small crypto helpers they
// rely on (password hashing, etc.).
//
// Capabilities:
//   - manage_config: Configuration and credential layering.
//   - manage_capabilities: Skills, MCP servers, and agent profile catalog management.
//
// Adapters:
//   - adapters/fs: File-system persistence for configuration.
package domain
