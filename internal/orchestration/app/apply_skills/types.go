package apply_skills

import (
	"errors"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// ErrNoAgentChosen is returned when there is no agent to publish to.
//
// It is not a failure of the machine but a missing decision: nobody said
// which agents the configuration goes into, so the apply has nothing to do
// and says so.
var ErrNoAgentChosen = errors.New("apply: no agent was chosen")

// conflict is a path that is already there and is not pandorx's.
//
// A conflict is not a failure: it is a decision that belongs to the
// person, and the apply reports it and goes on with the rest. A write
// that fails, on the other hand, stops the apply and undoes what it
// wrote.
type conflict struct {
	reason string
}

// Error returns the reason of the conflict.
func (c conflict) Error() string { return c.reason }

// Scope says where a publication lands.
//
// The scope of the machine is the file of the agent in the home of the
// person: every project of the machine shares it. The scope of the project
// is the file of the agent in the project: the client reads it with the
// context of the project, so the server it starts is started with the
// working directory of the project.
type Scope string

const (
	// ScopeMachine is the file of the agent in the home of the person.
	ScopeMachine Scope = "machine"

	// ScopeProject is the file of the agent in the project.
	ScopeProject Scope = "project"
)

// Request is what the person asked the apply to do.
type Request struct {
	// Preset replaces the global capability selection for this apply.
	Preset governance.CapabilityPreset

	// DryRun reports what would happen without writing anything.
	DryRun bool

	// AdoptPandorxSkills allows adoption of selected builtin Pandorx skills
	// after their previous contents have been backed up and verified.
	AdoptPandorxSkills bool

	// Scopes says where the MCP servers are published. It is empty when the
	// request publishes them only in the scope of the machine.
	Scopes []Scope

	// ProjectDir is the root of the project the scope of the project writes
	// into. The scope of the project is skipped when it is empty: a file of
	// the project is never written in the working directory of the process
	// by accident.
	ProjectDir string

	// MultiProviderDelegation indicates whether multi-provider delegation
	// across external CLIs is enabled. When false, MCP servers are not published
	// and skills are published with native subagent instructions.
	// Nil defaults to true.
	MultiProviderDelegation *bool

	// NativeAgents is the configured role-to-subagent map per host. In native
	// mode it is published inside the delegation skills.
	NativeAgents map[string]map[string]string

	// NativeRoleModels maps each Pandorx role to a canonical tier or model id
	// for native host subagents. Empty defaults to governance.DefaultNativeRoleModels().
	NativeRoleModels map[string]string

	// NativeProviderRoleModels maps per-(provider, role) overrides for native
	// host subagents, taking precedence over NativeRoleModels.
	NativeProviderRoleModels map[string]map[string]string
}

// IsMultiProviderDelegationEnabled returns whether multi-provider delegation is enabled.
func (r Request) IsMultiProviderDelegationEnabled() bool {
	if r.MultiProviderDelegation == nil {
		return true
	}
	return *r.MultiProviderDelegation
}

// Report is what the apply did, or what it would do.
type Report struct {
	// Published is what pandorx wrote, per agent.
	Published []Publication `json:"published"`

	// PublishedMCP is what pandorx wrote in agent MCP configurations.
	PublishedMCP []PublicationMCP `json:"published_mcp,omitempty"`

	// PublishedRoles is what pandorx wrote in agent role definitions.
	PublishedRoles []PublicationRole `json:"published_roles,omitempty"`

	// PublishedCommands is what pandorx wrote in agent slash commands.
	PublishedCommands []PublicationCommand `json:"published_commands,omitempty"`

	// PublishedHooks is what pandorx wrote in Git and agent lifecycle hooks.
	PublishedHooks []string `json:"published_hooks,omitempty"`

	// Skipped is what was not published, and why.
	Skipped []Skipped `json:"skipped"`

	// Removed is what the revert took away.
	Removed []Removal `json:"removed,omitempty"`

	// DryRun says the report is a plan and not a fact.
	DryRun bool `json:"dry_run,omitempty"`

	canonicalSkills []canonicalSyncSkill
	syncReferences  []syncSkillReference
}

type canonicalSyncSkill struct {
	ID            string
	Path          string
	Action        string
	BackupPath    string
	Written       bool
	BackupWritten bool
}

// Publication is one skill published for one agent.
type Publication struct {
	// Agent is the agent the skill was published for.
	Agent agents.AgentID `json:"agent"`

	// Skill is the identifier of the skill.
	Skill string `json:"skill"`

	// Mechanism is how the agent finds it: native, symlink or index.
	Mechanism string `json:"mechanism"`

	// Target is where the agent finds it.
	Target string `json:"target"`

	// Action says what happened.
	Action string `json:"action"`
}

// PublicationMCP is one MCP server published for one agent.
type PublicationMCP struct {
	Agent  agents.AgentID `json:"agent"`
	Server string         `json:"server"`
	Target string         `json:"target"`
	Action string         `json:"action"`
	// Scope says whether the entry went into the file of the machine or
	// into the file of the project.
	Scope Scope `json:"scope,omitempty"`
	// Digest is the fingerprint of the published entry, so a change by
	// somebody else can be told apart from the one pandorx wrote.
	Digest string `json:"digest,omitempty"`
	// Created says whether pandorx created the target file. Only a file
	// pandorx created is removed by a revert when it becomes empty.
	Created bool `json:"created,omitempty"`
}

// PublicationRole is one role published for one agent.
type PublicationRole struct {
	Agent   agents.AgentID `json:"agent"`
	Role    string         `json:"role"`
	Target  string         `json:"target"`
	Action  string         `json:"action"`
	Digest  string         `json:"digest,omitempty"`
	Created bool           `json:"created,omitempty"`
}

// PublicationCommand is one slash command published for one agent.
type PublicationCommand struct {
	Agent   agents.AgentID `json:"agent"`
	Command string         `json:"command"`
	Name    string         `json:"name"`
	Target  string         `json:"target"`
	Action  string         `json:"action"`
	Digest  string         `json:"digest,omitempty"`
	Created bool           `json:"created,omitempty"`
}

// The actions a publication can have.
const (
	// ActionWritten says the file was written by this run.
	ActionWritten = "written"

	// ActionUnchanged says the skill was already published and nothing
	// changed.
	ActionUnchanged = "unchanged"

	// ActionAdopted says the body was already in the canonical layer and
	// pandorx did not write it.
	ActionAdopted = "adopted"
)

// Skipped is something the apply did not publish, and why.
type Skipped struct {
	// Agent is the agent the skill was meant for, when the skip is about
	// one agent.
	Agent agents.AgentID `json:"agent,omitempty"`

	// Skill is the identifier of the skill, when the skip is about one
	// skill.
	Skill string `json:"skill,omitempty"`

	// Reason says why it was skipped, in words the person can read.
	Reason string `json:"reason"`
}

// Removal is one thing the revert took away.
type Removal struct {
	// Agent is the agent the thing belonged to.
	Agent agents.AgentID `json:"agent,omitempty"`

	// Skill is the identifier of the skill, when the removal is about one skill.
	Skill string `json:"skill,omitempty"`

	// Role is the identifier of the role, when the removal is about one role.
	Role string `json:"role,omitempty"`

	// Command is the identifier of the command, when the removal is about one command.
	Command string `json:"command,omitempty"`

	// Target is what was removed.
	Target string `json:"target"`

	// Action says what happened.
	Action string `json:"action"`
}

// The actions a removal can have.
const (
	// ActionRemoved says the thing is gone.
	ActionRemoved = "removed"

	// ActionKept says the thing was left alone: it was not pandorx's, or
	// somebody changed it after pandorx wrote it.
	ActionKept = "kept"

	// ActionRestored says a pre-adoption canonical body was restored.
	ActionRestored = "restored"
)
