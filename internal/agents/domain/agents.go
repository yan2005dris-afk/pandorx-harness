// Package agents manages supported external coding agents installed on the
// host machine, their configuration locations, and pandorx-managed skills.
//
// An "external agent" is a third-party coding-agent CLI installed on the
// machine (e.g. Claude Code, Codex, Antigravity, MiniMax Code). It is not the
// same concept as the governance "agent profile", which is a capability bundle
// (skills plus MCP servers) that pandorx resolves and records as provenance.
package domain

// AgentID identifies one supported external agent.
type AgentID string

// The supported external agents. The registry in the detect adapter is the
// single source of truth for membership; these constants are the stable
// identifiers used by the CLI contract and by the manifest format.
//
// The set is deliberately narrow: an agent earns a place here when pandorx
// knows its real configuration contract, not because some executable with a
// similar name exists on the machine.
const (
	AgentClaude      AgentID = "claude"
	AgentCodex       AgentID = "codex"
	AgentAntigravity AgentID = "antigravity"
	AgentMCode       AgentID = "mcode"
	AgentOpenCode    AgentID = "opencode"
	AgentJunie       AgentID = "junie"
)

// AgentStatus classifies the detection outcome for one agent.
type AgentStatus string

const (
	// AgentStatusNotInstalled means no known binary for the agent was found.
	AgentStatusNotInstalled AgentStatus = "not_installed"
	// AgentStatusInstalled means at least one known binary was found.
	AgentStatusInstalled AgentStatus = "installed"
)

// LocationKind classifies a configuration location.
type LocationKind string

const (
	// LocationConfig is a configuration file the agent reads.
	LocationConfig LocationKind = "config"
	// LocationState is a file holding session state or credentials. A state
	// location is never a write target.
	LocationState LocationKind = "state"
	// LocationDirectory is a directory holding agents, skills or plugins.
	LocationDirectory LocationKind = "directory"
)

// ConfigLocation is one configuration path that belongs to an agent.
type ConfigLocation struct {
	Path     string       `json:"path"`
	Kind     LocationKind `json:"kind"`
	Exists   bool         `json:"exists"`
	IsDir    bool         `json:"is_dir"`
	Writable bool         `json:"writable"`
	Purpose  string       `json:"purpose"`
	// ProbeError is set when the path could not be inspected. A location
	// with a probe error is unknown, not absent.
	ProbeError string `json:"probe_error,omitempty"`
}

// Detection is the result of inspecting one external agent on the machine.
type Detection struct {
	ID             AgentID          `json:"id"`
	DisplayName    string           `json:"display_name"`
	Status         AgentStatus      `json:"status"`
	ExecutablePath string           `json:"executable_path,omitempty"`
	Version        string           `json:"version,omitempty"`
	VersionError   string           `json:"version_error,omitempty"`
	Locations      []ConfigLocation `json:"locations"`
	// Managed is nil when the managed state is unknown, for example when the
	// manifest could not be read. The JSON payload renders that state as
	// null, so a consumer cannot read a false "not managed" out of it.
	Managed *bool `json:"managed"`
	// ManagedNote explains a managed agent.
	ManagedNote string `json:"managed_note,omitempty"`
	// ManifestError is set when the managed-state manifest could not be
	// read. The managed state is then unknown, not false.
	ManifestError string `json:"manifest_error,omitempty"`
}
