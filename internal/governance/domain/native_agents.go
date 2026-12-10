package domain

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// NativeAgentRoles are the Pandorx roles a host-native subagent can fulfil.
var NativeAgentRoles = []string{"orchestrator", "planner", "implementer", "reviewer"}

// nativeAgentName is a subagent name as the hosts store it: one file name
// without extension, so no separators, spaces or traversal.
var nativeAgentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// NativeAgentFor returns the native subagent that fulfils role on host. Without
// a configured entry it is the role name: Pandorx publishes each role as a
// subagent under that name.
func (c *Config) NativeAgentFor(host, role string) string {
	if c != nil {
		if agent := c.NativeAgents[host][role]; agent != "" {
			return agent
		}
	}
	return role
}

// SetNativeAgent assigns the native subagent of role on host. An empty agent
// removes the entry so the role falls back to its default.
func (c *Config) SetNativeAgent(host, role, agent string) error {
	host, role, agent = strings.TrimSpace(host), strings.TrimSpace(role), strings.TrimSpace(agent)
	if host == "" {
		return fmt.Errorf("native agent: host is required")
	}
	if !slices.Contains(NativeAgentRoles, role) {
		return fmt.Errorf("native agent: unknown role %q (want one of %s)", role, strings.Join(NativeAgentRoles, ", "))
	}
	if agent == "" {
		delete(c.NativeAgents[host], role)
		if len(c.NativeAgents[host]) == 0 {
			delete(c.NativeAgents, host)
		}
		if len(c.NativeAgents) == 0 {
			c.NativeAgents = nil
		}
		return nil
	}
	if !nativeAgentName.MatchString(agent) {
		return fmt.Errorf("native agent: %q is not a subagent name", agent)
	}
	if c.NativeAgents == nil {
		c.NativeAgents = map[string]map[string]string{}
	}
	if c.NativeAgents[host] == nil {
		c.NativeAgents[host] = map[string]string{}
	}
	c.NativeAgents[host][role] = agent
	return nil
}

// RenderNativeAgentsSection renders the configured role-to-subagent map as a
// Markdown section for the native-mode skills. The skill body is shared by
// every host, so the section lists all of them; each host reads its own rows.
// It returns "" when nothing is configured.
func RenderNativeAgentsSection(m map[string]map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	hosts := make([]string, 0, len(m))
	for host := range m {
		hosts = append(hosts, host)
	}
	sort.Strings(hosts)
	var b strings.Builder
	b.WriteString("\n## Agentes nativos por rol\n\n")
	b.WriteString("Cuando lances un subagente nativo para un rol, usa el agente de tu anfitrión en esta tabla.\n")
	b.WriteString("Un rol que no aparece usa el subagente publicado con el nombre del rol.\n\n")
	b.WriteString("| Anfitrión | Rol | Subagente |\n|---|---|---|\n")
	for _, host := range hosts {
		for _, role := range NativeAgentRoles {
			if agent := m[host][role]; agent != "" {
				fmt.Fprintf(&b, "| %s | %s | `%s` |\n", host, role, agent)
			}
		}
	}
	return b.String()
}
