package domain

// SchemaAgentsManifest is the schema id of the manifest of the agents.
const SchemaAgentsManifest = "pandorx.agents.manifest/v2"

// Manifest is what pandorx knows about the agents of this machine.
//
// It answers two questions: what the person chose —the targets— and what
// pandorx wrote in the homes of those agents —the published records.
//
// The first version of the manifest was a map of agent ids to a boolean: it
// said which agents pandorx had touched and nothing else. That version is
// still read, because a machine that has one keeps it until the next setup.
type Manifest struct {
	// Version is the version of the schema.
	Version int `json:"version"`

	// Global is the machine-scoped part. The configuration of the machine
	// applies to every project, so the machine scope is the one that
	// matters today.
	Global ManifestScope `json:"global"`
}

// ManifestScope is one scope of the manifest.
type ManifestScope struct {
	// Targets is what the person chose.
	Targets ManifestTargets `json:"targets"`

	// Published is what pandorx wrote, per agent. An agent that is not in
	// the map was not touched.
	Published map[AgentID]PublishedAgent `json:"published,omitempty"`

	// Canonical is what pandorx wrote in the shared canonical layer.
	//
	// The canonical is not per agent: it is the one file the agents that
	// read it natively share. It is recorded apart because it is undone
	// apart — a canonical that no agent points at anymore goes away, and
	// one that another agent still points at stays.
	Canonical []CanonicalSkill `json:"canonical,omitempty"`
}

// ManifestTargets is the choice of the person.
//
// The agents are the ones the configuration goes into, and the skills are the
// ones that go with them. The roles are the ones of the catalog: they are not
// a choice, they are the frame the skills belong to.
type ManifestTargets struct {
	// Agents are the agents the configuration goes into.
	Agents []AgentID `json:"agents"`

	// Roles are the roles of the catalog.
	Roles []string `json:"roles"`

	// Skills are the skills the person chose.
	Skills []string `json:"skills"`

	// MCPServers are the MCP servers the person chose.
	MCPServers []string `json:"mcp_servers,omitempty"`

	// AgentMCPServers replaces the global list for agents with an explicit entry.
	AgentMCPServers map[AgentID][]string `json:"agent_mcp_servers,omitempty"`

	// AgentSkills is the per-agent explicit skills chosen by the person.
	AgentSkills map[AgentID][]string `json:"agent_skills,omitempty"`
}

// deduplicateStrings returns a slice with duplicates removed, preserving order,
// filtering out empty strings.
func deduplicateStrings(strs []string) []string {
	seen := make(map[string]bool)
	var result []string
	for _, s := range strs {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		result = append(result, s)
	}
	return result
}

// SkillsForAgent returns the skills for the given agent id, combining
// the skills common to every targeted agent with the explicit skills of
// this one.
func (t ManifestTargets) SkillsForAgent(id AgentID, roleSkills []string) []string {
	ids := append([]string{}, roleSkills...)
	ids = append(ids, t.Skills...)
	if explicit, ok := t.AgentSkills[id]; ok {
		ids = append(ids, explicit...)
	}
	return deduplicateStrings(ids)
}

// MCPServersForAgent returns a fresh list, including explicit empty overrides.
func (t ManifestTargets) MCPServersForAgent(id AgentID) []string {
	if explicit, ok := t.AgentMCPServers[id]; ok {
		return deduplicateStrings(explicit)
	}
	return deduplicateStrings(t.MCPServers)
}

// PublishedAgent is what pandorx wrote in the home of an agent.
type PublishedAgent struct {
	// Roles are the roles published into this agent.
	Roles []PublishedRole `json:"roles,omitempty"`

	// Skills are the skills published, and how.
	Skills []PublishedSkill `json:"skills"`

	// MCPServers are the MCP servers published, and where.
	MCPServers []PublishedMCPServer `json:"mcp_servers,omitempty"`

	// Commands are the slash commands published into this agent.
	Commands []PublishedCommand `json:"commands,omitempty"`

	// Index is the index file pandorx wrote for this agent, when its
	// mechanism is an index. It is apart from the skills because the file
	// is shared by all of them: undoing one skill does not undo the file.
	Index *IndexFile `json:"index,omitempty"`
}

// PublishedCommand is one slash command published in an agent.
type PublishedCommand struct {
	// ID is the identifier of the command (e.g. "status", "delegate").
	ID string `json:"id"`

	// Name is the display/slash command name (e.g. "pandorx:status").
	Name string `json:"name"`

	// Target is the file where the command definition was written.
	Target string `json:"target"`

	// Digest is the fingerprint of the published command definition.
	Digest string `json:"digest,omitempty"`

	// Created says whether pandorx created the file.
	Created bool `json:"created,omitempty"`
}

// PublishedRole is one role published in an agent.
type PublishedRole struct {
	// ID is the identifier of the role.
	ID string `json:"id"`

	// Target is the file where the role definition was written.
	Target string `json:"target"`

	// Digest is the fingerprint of the published role definition.
	Digest string `json:"digest,omitempty"`

	// Created says whether pandorx created the file.
	Created bool `json:"created,omitempty"`
}

// IndexFile is the index file of an agent whose mechanism is an index.
type IndexFile struct {
	// Path is the index file.
	Path string `json:"path"`

	// Created says whether pandorx created the file or found it already
	// there. A file the person owns is emptied of pandorx's entries, never
	// deleted.
	Created bool `json:"created,omitempty"`

	// Entries are the entries pandorx wrote, in the order it wrote them.
	Entries []IndexEntry `json:"entries,omitempty"`
}

// IndexEntry is one entry of an index file.
type IndexEntry struct {
	// Path is the directory the entry points at.
	Path string `json:"path"`

	// IncludeOnly names the items of that directory the entry loads.
	IncludeOnly []string `json:"include_only,omitempty"`
}

// CanonicalSkill is one skill in the shared canonical layer.
type CanonicalSkill struct {
	// References records digests of companion files created by Pandorx.
	References map[string]string `json:"references,omitempty"`
	// ID is the identifier of the skill.
	ID string `json:"id"`

	// Path is the canonical file.
	Path string `json:"path"`

	// Source is where the body came from.
	Source string `json:"source"`

	// Digest is the fingerprint of the body pandorx published.
	Digest string `json:"digest,omitempty"`

	// BackupPath and BackupDigest identify the pre-adoption body, when one
	// was preserved while adopting a builtin Pandorx skill.
	BackupPath   string `json:"backup_path,omitempty"`
	BackupDigest string `json:"backup_digest,omitempty"`

	// Created says whether pandorx wrote the file or found it already
	// there. Only what pandorx wrote is undone.
	Created bool `json:"created,omitempty"`
}

// PublishedSkill is one skill published in an agent.
//
// The kind tells how it was published, because a reference and a copy are
// undone in different ways: a reference loses its link, a copy is regenerated
// and the old one removed.
type PublishedSkill struct {
	// ID is the identifier of the skill.
	ID string `json:"id"`

	// Target is where it was written.
	Target string `json:"target"`

	// Kind is the mechanism: native, symlink or index.
	Kind string `json:"kind"`

	// Source is the canonical file it came from.
	Source string `json:"source"`

	// Digest is the fingerprint of the canonical file, so a change by
	// somebody else can be told apart from the one pandorx wrote.
	Digest string `json:"digest,omitempty"`

	// Created says whether pandorx wrote the target or found it already
	// there. Only what pandorx wrote is undone.
	Created bool `json:"created,omitempty"`
}

// PublishedMCPServer is one MCP server published in an agent.
//
// The digest is the fingerprint of the published entry, so a change by
// somebody else can be told apart from the one pandorx wrote. The target
// is the agent's MCP config file; the format is decided by the agent.
type PublishedMCPServer struct {
	// ID is the identifier of the MCP server.
	ID string `json:"id"`

	// Target is where it was written.
	Target string `json:"target"`

	// Scope says whether the entry went into the file of the machine or
	// into the file of the project.
	Scope string `json:"scope,omitempty"`

	// Digest of the published entry.
	Digest string `json:"digest,omitempty"`

	// Created says whether pandorx created the target file. Only a file
	// pandorx created is removed when a revert empties it.
	Created bool `json:"created,omitempty"`
}

// The mechanisms a skill can be published with.
const (
	// PublishedNative means the agent finds the file by itself.
	PublishedNative = "native"

	// PublishedSymlink means the agent finds a link that points to the
	// canonical file.
	PublishedSymlink = "symlink"

	// PublishedIndex means the agent reads an index that points to the
	// canonical file.
	PublishedIndex = "index"
)
