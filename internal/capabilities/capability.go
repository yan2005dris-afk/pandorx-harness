package capabilities

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/config"
)

// ErrCapabilityNotFound is returned when a capability is not in the catalog
// that was asked for it. A caller that reads more than one catalog uses it to
// tell an absent record from a broken store.
var ErrCapabilityNotFound = errors.New("governance: capability not found")

// ErrMCPServerReferenced is returned when an agent profile still uses a server.
var ErrMCPServerReferenced = errors.New("governance: MCP server is referenced")

// MCPTransport identifies how an MCP server is reached.
type MCPTransport string

const (
	MCPTransportStdio MCPTransport = "stdio"
	MCPTransportHTTP  MCPTransport = "http"
	MCPTransportSSE   MCPTransport = "sse"
)

// CapabilityKind identifies the kind of capability in provenance records.
type CapabilityKind string

const (
	CapabilityKindSkill        CapabilityKind = "skill"
	CapabilityKindMCPServer    CapabilityKind = "mcp_server"
	CapabilityKindAgentProfile CapabilityKind = "agent_profile"
)

// Skill is a provider-neutral reusable instruction bundle.
type Skill struct {
	ID          string `yaml:"id" json:"id"`
	Version     string `yaml:"version" json:"version"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	Source      string `yaml:"source,omitempty" json:"source,omitempty"`
	// Path is where the SKILL.md of this skill is.
	//
	// It is optional: a skill that comes from a package the person has not
	// installed yet has no file to point at, and the catalog can still hold
	// it. But a body that is named has to name a skill file in an absolute
	// place, because the installer resolves the path against the home of the
	// person and not against wherever it happens to run.
	Path        string `yaml:"path,omitempty" json:"path,omitempty"`
	Recommended bool   `yaml:"recommended,omitempty" json:"recommended,omitempty"`
	// ProviderMetadata carries provider-specific hints. The key "install"
	// holds the command used to install the skill when it is missing
	// (e.g. "npx impeccable install").
	ProviderMetadata map[string]string `yaml:"provider_metadata,omitempty" json:"provider_metadata,omitempty"`
	// Dependencies are the runtime tools required to run the install
	// command (e.g. "npm", "go"). Empty when no external dependency is
	// needed.
	Dependencies []string `yaml:"dependencies,omitempty" json:"dependencies,omitempty"`
}

// MCPServer describes an MCP endpoint without containing credentials.
type MCPServer struct {
	ID          string       `yaml:"id" json:"id"`
	Version     string       `yaml:"version" json:"version"`
	Description string       `yaml:"description,omitempty" json:"description,omitempty"`
	Source      string       `yaml:"source,omitempty" json:"source,omitempty"`
	Recommended bool         `yaml:"recommended,omitempty" json:"recommended,omitempty"`
	Transport   MCPTransport `yaml:"transport" json:"transport"`
	Command     []string     `yaml:"command,omitempty" json:"command,omitempty"`
	// Binary is the executable name expected on PATH for stdio servers
	// (e.g. "codegraph", "codebase-memory-mcp", "pandorx"). Empty for
	// remote HTTP/SSE servers that require no local binary.
	Binary string `yaml:"binary,omitempty" json:"binary,omitempty"`
	// InstallCommand is the command used to install the tool when it is
	// missing (e.g. "npm install -g @codegraph/cli"). Empty when no
	// automated install recipe is known.
	// Dependencies are the runtime tools required to run the install
	// command (e.g. "npm", "go"). Empty when no external dependency is
	// needed.
	InstallCommand string            `yaml:"install_command,omitempty" json:"install_command,omitempty"`
	Dependencies   []string          `yaml:"dependencies,omitempty" json:"dependencies,omitempty"`
	URL            string            `yaml:"url,omitempty" json:"url,omitempty"`
	EnvRefs        map[string]string `yaml:"env_refs,omitempty" json:"env_refs,omitempty"`
	Capabilities   []string          `yaml:"capabilities,omitempty" json:"capabilities,omitempty"`
}

// AgentProfile is a named composition of skills and MCP servers.
type AgentProfile struct {
	ID               string                  `yaml:"id" json:"id"`
	Version          string                  `yaml:"version" json:"version"`
	Description      string                  `yaml:"description,omitempty" json:"description,omitempty"`
	Source           string                  `yaml:"source,omitempty" json:"source,omitempty"`
	Provider         string                  `yaml:"provider,omitempty" json:"provider,omitempty"`
	Model            string                  `yaml:"model,omitempty" json:"model,omitempty"`
	ProviderDefaults map[string]string       `yaml:"provider_defaults,omitempty" json:"provider_defaults,omitempty"`
	Explanation      config.ExplanationLevel `yaml:"explanation,omitempty" json:"explanation,omitempty"`
	Audience         config.Audience         `yaml:"audience,omitempty" json:"audience,omitempty"`
	SkillIDs         []string                `yaml:"skill_ids,omitempty" json:"skill_ids,omitempty"`
	MCPServerIDs     []string                `yaml:"mcp_server_ids,omitempty" json:"mcp_server_ids,omitempty"`
	ToolAllowlist    []string                `yaml:"tool_allowlist,omitempty" json:"tool_allowlist,omitempty"`
}

// EffectiveExplanation is the level the role explains with. A role that
// names no level falls back to the default, so a profile written before the
// level existed keeps working.
func (p AgentProfile) EffectiveExplanation() config.ExplanationLevel {
	if p.Explanation == "" {
		return config.DefaultExplanationLevel
	}
	return p.Explanation
}

// EffectiveAudience is who the role explains to. A role that names no
// audience falls back to the person.
func (p AgentProfile) EffectiveAudience() config.Audience {
	if p.Audience == "" {
		return config.DefaultAudience
	}
	return p.Audience
}

// ResolvedCapability is the immutable identity/version recorded when a profile is selected.
type ResolvedCapability struct {
	ID      string         `yaml:"id" json:"id"`
	Version string         `yaml:"version" json:"version"`
	Kind    CapabilityKind `yaml:"kind" json:"kind"`
}

// ResolvedCapabilities is suitable for lineage provenance.
type ResolvedCapabilities struct {
	ProfileID      string               `yaml:"profile_id" json:"profile_id"`
	ProfileVersion string               `yaml:"profile_version" json:"profile_version"`
	Skills         []ResolvedCapability `yaml:"skills,omitempty" json:"skills,omitempty"`
	MCPServers     []ResolvedCapability `yaml:"mcp_servers,omitempty" json:"mcp_servers,omitempty"`
	// ToolAllowlist is empty when the profile carries no restriction.
	// An empty list means unrestricted, never "no tool at all".
	ToolAllowlist []string `yaml:"tool_allowlist,omitempty" json:"tool_allowlist,omitempty"`
}

var capabilityIDPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._:-]*[a-z0-9])?$`)
var versionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
var toolPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*$`)

func validateIdentity(kind, id, version string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%s: id is required", kind)
	}
	if !capabilityIDPattern.MatchString(id) {
		return fmt.Errorf("%s %q: id must contain only lowercase letters, digits, '.', '_' or '-'", kind, id)
	}
	if strings.TrimSpace(version) == "" {
		return fmt.Errorf("%s %q: version is required", kind, id)
	}
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("%s %q: version contains unsafe characters", kind, id)
	}
	return nil
}

func (s Skill) Validate() error {
	if err := validateIdentity("skill", s.ID, s.Version); err != nil {
		return err
	}
	return s.validateBody()
}

// validateBody checks the pointer to the body of the skill.
//
// An empty path is not an error: the skill has no body yet, and the installer
// reports it instead of publishing an empty one. A path that is named has to
// name a SKILL.md in an absolute place: a relative path would be resolved
// against whatever process runs the installer, and the body would land
// somewhere nobody looks for it.
func (s Skill) validateBody() error {
	if strings.TrimSpace(s.Path) == "" {
		return nil
	}
	if !strings.HasSuffix(s.Path, "SKILL.md") {
		return fmt.Errorf("skill %q: path %q must point to a SKILL.md", s.ID, s.Path)
	}
	isHome := strings.HasPrefix(s.Path, "~/") || strings.HasPrefix(s.Path, `~\`)
	if !filepath.IsAbs(s.Path) && !isHome {
		return fmt.Errorf("skill %q: path %q must be absolute or start with the home", s.ID, s.Path)
	}
	return nil
}

func (m MCPServer) Validate() error {
	if err := validateIdentity("MCP server", m.ID, m.Version); err != nil {
		return err
	}
	switch m.Transport {
	case MCPTransportStdio:
		if len(m.Command) == 0 || strings.TrimSpace(m.Command[0]) == "" {
			return fmt.Errorf("MCP server %q: stdio transport requires a command", m.ID)
		}
	case MCPTransportHTTP, MCPTransportSSE:
		if strings.TrimSpace(m.URL) == "" {
			return fmt.Errorf("MCP server %q: %s transport requires a URL", m.ID, m.Transport)
		}
	default:
		return fmt.Errorf("MCP server %q: unsupported transport %q (valid: stdio, http, sse)", m.ID, m.Transport)
	}
	for name, ref := range m.EnvRefs {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(ref) == "" {
			return fmt.Errorf("MCP server %q: environment references require non-empty names and references", m.ID)
		}
		if looksLikeSecret(ref) {
			return fmt.Errorf("MCP server %q: environment reference %q appears to contain a raw secret; use env://, keychain://, or secret://", m.ID, name)
		}
	}
	seen := map[string]bool{}
	for _, capability := range m.Capabilities {
		if !toolPattern.MatchString(capability) || strings.TrimSpace(capability) == "" {
			return fmt.Errorf("MCP server %q: invalid capability %q", m.ID, capability)
		}
		if seen[capability] {
			return fmt.Errorf("MCP server %q: duplicate capability %q", m.ID, capability)
		}
		seen[capability] = true
	}
	return nil
}

func looksLikeSecret(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	return !(strings.HasPrefix(v, "env://") || strings.HasPrefix(v, "keychain://") || strings.HasPrefix(v, "secret://")) && (strings.Contains(v, "sk-") || strings.Contains(v, "token") || strings.Contains(v, "secret") || strings.Contains(v, "password") || len(v) > 80)
}

func (p AgentProfile) Validate() error {
	if err := validateIdentity("agent profile", p.ID, p.Version); err != nil {
		return err
	}
	if p.Explanation != "" && !p.Explanation.Valid() {
		return fmt.Errorf("agent profile %q: invalid explanation level %q (valid: why, context, detailed)", p.ID, p.Explanation)
	}
	if p.Audience != "" && !p.Audience.Valid() {
		return fmt.Errorf("agent profile %q: invalid audience %q (valid: person, agent)", p.ID, p.Audience)
	}
	seen := map[string]bool{}
	for _, id := range p.SkillIDs {
		if !capabilityIDPattern.MatchString(id) {
			return fmt.Errorf("agent profile %q: invalid skill reference %q", p.ID, id)
		}
		if seen[id] {
			return fmt.Errorf("agent profile %q: duplicate skill reference %q", p.ID, id)
		}
		seen[id] = true
	}
	seen = map[string]bool{}
	for _, id := range p.MCPServerIDs {
		if !capabilityIDPattern.MatchString(id) {
			return fmt.Errorf("agent profile %q: invalid MCP server reference %q", p.ID, id)
		}
		if seen[id] {
			return fmt.Errorf("agent profile %q: duplicate MCP server reference %q", p.ID, id)
		}
		seen[id] = true
	}
	seen = map[string]bool{}
	for _, tool := range p.ToolAllowlist {
		if !toolPattern.MatchString(tool) || strings.TrimSpace(tool) == "" {
			return fmt.Errorf("agent profile %q: invalid tool allowlist entry %q", p.ID, tool)
		}
		if seen[tool] {
			return fmt.Errorf("agent profile %q: duplicate tool allowlist entry %q", p.ID, tool)
		}
		seen[tool] = true
	}
	return nil
}

func (p AgentProfile) Resolve(skills []Skill, servers []MCPServer) (ResolvedCapabilities, error) {
	if err := p.Validate(); err != nil {
		return ResolvedCapabilities{}, err
	}
	skillMap, serverMap := map[string]Skill{}, map[string]MCPServer{}
	for _, s := range skills {
		if err := s.Validate(); err != nil {
			return ResolvedCapabilities{}, err
		}
		skillMap[s.ID] = s
	}
	for _, m := range servers {
		if err := m.Validate(); err != nil {
			return ResolvedCapabilities{}, err
		}
		serverMap[m.ID] = m
	}
	r := ResolvedCapabilities{ProfileID: p.ID, ProfileVersion: p.Version, ToolAllowlist: append([]string{}, p.ToolAllowlist...)}
	for _, id := range p.SkillIDs {
		s, ok := skillMap[id]
		if !ok {
			return ResolvedCapabilities{}, fmt.Errorf("agent profile %q: skill %q not found", p.ID, id)
		}
		r.Skills = append(r.Skills, ResolvedCapability{ID: s.ID, Version: s.Version, Kind: CapabilityKindSkill})
	}
	for _, id := range p.MCPServerIDs {
		m, ok := serverMap[id]
		if !ok {
			return ResolvedCapabilities{}, fmt.Errorf("agent profile %q: MCP server %q not found", p.ID, id)
		}
		r.MCPServers = append(r.MCPServers, ResolvedCapability{ID: m.ID, Version: m.Version, Kind: CapabilityKindMCPServer})
	}
	return r, nil
}

func SortResolved(r *ResolvedCapabilities) {
	sort.Slice(r.Skills, func(i, j int) bool { return r.Skills[i].ID < r.Skills[j].ID })
	sort.Slice(r.MCPServers, func(i, j int) bool { return r.MCPServers[i].ID < r.MCPServers[j].ID })
}
