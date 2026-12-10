package main

import (
	"context"
	govfs "github.com/yan2005dris-afk/pandorx/internal/governance/adapters/fs"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"os"
	"path/filepath"
	"slices"
	"strings"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/tui"
)

var _ tui.NativeAgentsConfigurator = (*setupConfig)(nil)
var _ tui.NativeRoleModelsConfigurator = (*setupConfig)(nil)
var _ tui.NativeProviderRoleModelsConfigurator = (*setupConfig)(nil)

// NativeAgents reads the machine's role-to-subagent map per host.
func (c *setupConfig) NativeAgents(ctx context.Context) (map[string]map[string]string, error) {
	return c.service.NativeAgents(ctx)
}

// SetNativeAgent stores which native subagent fulfils role on host.
func (c *setupConfig) SetNativeAgent(ctx context.Context, host, role, agent string) error {
	return c.service.SetNativeAgent(ctx, host, role, agent)
}

// NativeRoleModels reads the effective native subagent tier/model map per role.
func (c *setupConfig) NativeRoleModels(ctx context.Context) (map[string]string, error) {
	return c.service.NativeRoleModels(ctx)
}

// SetNativeRoleModels persists the native subagent tier/model map per role.
func (c *setupConfig) SetNativeRoleModels(ctx context.Context, models map[string]string) error {
	return c.service.SetNativeRoleModels(ctx, models)
}

// NativeProviderRoleModels reads per-(provider, role) native subagent model overrides.
func (c *setupConfig) NativeProviderRoleModels(ctx context.Context) (map[string]map[string]string, error) {
	return c.service.NativeProviderRoleModels(ctx)
}

// SetNativeProviderRoleModel persists a single (provider, role) -> model override.
func (c *setupConfig) SetNativeProviderRoleModel(ctx context.Context, provider, role, model string) error {
	return c.service.SetNativeProviderRoleModel(ctx, provider, role, model)
}

// NativeAgentHosts lists the host agents Pandorx knows.
func (c *setupConfig) NativeAgentHosts() []string {
	var hosts []string
	for _, d := range agents.Registry() {
		hosts = append(hosts, string(d.ID))
	}
	return hosts
}

// NativeAgentChoices lists the subagents a host exposes: the definition files
// (.md or .toml) in its subagent directories, by name, sorted.
func (c *setupConfig) NativeAgentChoices(host string) []string {
	home := c.home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	project, _ := os.Getwd()
	var names []string
	for _, d := range agents.Registry() {
		if string(d.ID) != host {
			continue
		}
		for _, loc := range agents.ResolveLocations(d, home, project, os.Getenv(d.Root.EnvVar)) {
			if loc.Kind != agents.LocationDirectory || !isSubagentLocation(loc) {
				continue
			}
			entries, err := os.ReadDir(loc.Path)
			if err != nil {
				continue
			}
			for _, e := range entries {
				ext := filepath.Ext(e.Name())
				if e.IsDir() || (ext != ".md" && ext != ".toml") {
					continue
				}
				if name := strings.TrimSuffix(e.Name(), ext); !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		}
	}
	slices.Sort(names)
	return names
}

// isSubagentLocation matches the directories where a host keeps subagent
// definitions, by the purpose the registry declares.
func isSubagentLocation(loc agents.ResolvedLocation) bool {
	purpose := strings.ToLower(loc.Purpose)
	if strings.Contains(purpose, "memory") {
		return false
	}
	return strings.Contains(purpose, "subagent") || strings.Contains(purpose, "custom agent")
}

var _ tui.NativeOverflowConfigurator = (*setupConfig)(nil)

// NativeOverflowAllowed reads the project's native overflow decision.
func (c *setupConfig) NativeOverflowAllowed(ctx context.Context) (bool, error) {
	return govfs.NewNativeOverflowPolicyFS(projectNativeOverflowStore(".")).NativeOverflowAllowed(ctx)
}

// SetNativeOverflow stores the project's native overflow decision.
func (c *setupConfig) SetNativeOverflow(_ context.Context, allowed bool) error {
	reason := "desactivado en el setup de pandorx"
	if allowed {
		reason = "activado en el setup de pandorx"
	}
	return projectNativeOverflowStore(".").Save(governance.DelegationPolicy{Allowed: allowed, Reason: reason, Source: "pandorx setup"})
}
