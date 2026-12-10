package domain

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// Canonical model tier constants for native host subagents.
const (
	NativeTierLite      = "lite"
	NativeTierFast      = "fast"
	NativeTierReasoning = "reasoning"
	NativeTierInherit   = "inherit"
)

// NativeRoleModelTiers lists the canonical tiers in cycling order.
var NativeRoleModelTiers = []string{
	NativeTierLite,
	NativeTierFast,
	NativeTierReasoning,
	NativeTierInherit,
}

// NativeRoleModelRoles lists the canonical roles that carry native model tiers.
var NativeRoleModelRoles = []string{
	"researcher",
	"implementer",
	"reviewer",
	"orchestrator",
}

// NativeSubagentRoles lists the 3 subagent roles configurable per provider.
var NativeSubagentRoles = []string{
	"researcher",
	"implementer",
	"reviewer",
}

// DefaultNativeRoleModels returns a fresh map of the default canonical tier
// assigned to each native subagent role.
func DefaultNativeRoleModels() map[string]string {
	return map[string]string{
		"researcher":   NativeTierLite,
		"implementer":  NativeTierFast,
		"reviewer":     NativeTierReasoning,
		"orchestrator": NativeTierInherit,
	}
}

// EffectiveNativeRoleModels returns DefaultNativeRoleModels overlaid with any
// non-empty entries configured on c.
func (c *Config) EffectiveNativeRoleModels() map[string]string {
	out := DefaultNativeRoleModels()
	if c == nil {
		return out
	}
	for role, val := range c.NativeRoleModels {
		r := strings.ToLower(strings.TrimSpace(role))
		v := strings.TrimSpace(val)
		if r != "" && v != "" {
			out[r] = v
		}
	}
	return out
}

// SetNativeRoleModels validates and stores the native role-to-tier/model map.
// Empty values are omitted; an empty resulting map clears NativeRoleModels.
func (c *Config) SetNativeRoleModels(models map[string]string) error {
	cleaned := make(map[string]string, len(models))
	for role, val := range models {
		r := strings.ToLower(strings.TrimSpace(role))
		if r == "" {
			return fmt.Errorf("native role model: role cannot be empty")
		}
		v := strings.TrimSpace(val)
		if v == "" {
			continue
		}
		if strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("native role model: invalid value %q for role %q", val, r)
		}
		cleaned[r] = v
	}
	if len(cleaned) == 0 {
		c.NativeRoleModels = nil
		return nil
	}
	c.NativeRoleModels = maps.Clone(cleaned)
	return nil
}

// ResolveNativeModel translates a canonical tier ("lite", "fast", "reasoning",
// "inherit") into the target agent's native model identifier, or passes through
// an explicit model string or tier name cleanly.
func ResolveNativeModel(agentID, tierOrModel string) string {
	val := strings.TrimSpace(tierOrModel)
	if val == "" {
		return ""
	}
	tier := strings.ToLower(val)
	switch strings.ToLower(strings.TrimSpace(agentID)) {
	case "antigravity":
		switch tier {
		case NativeTierLite:
			return "flash_lite"
		case NativeTierFast:
			return "flash"
		case NativeTierReasoning:
			return "pro"
		case NativeTierInherit:
			return NativeTierInherit
		default:
			return val
		}
	case "claude", "claude-code":
		switch tier {
		case NativeTierLite:
			return "haiku"
		case NativeTierFast:
			return "sonnet"
		case NativeTierReasoning:
			return "opus"
		case NativeTierInherit:
			return NativeTierInherit
		default:
			return val
		}
	default:
		if slices.Contains(NativeRoleModelTiers, tier) {
			return tier
		}
		return val
	}
}

// SetNativeProviderRoleModel assigns a native model identifier or tier to
// (provider, role). An empty model removes the override so the role falls back
// to global tiers / defaults.
func (c *Config) SetNativeProviderRoleModel(provider, role, model string) error {
	p := strings.ToLower(strings.TrimSpace(provider))
	r := strings.ToLower(strings.TrimSpace(role))
	m := strings.TrimSpace(model)
	if p == "" {
		return fmt.Errorf("native provider role model: provider cannot be empty")
	}
	if !slices.Contains(NativeSubagentRoles, r) {
		return fmt.Errorf("native provider role model: unknown role %q (want one of %s)", role, strings.Join(NativeSubagentRoles, ", "))
	}
	if strings.ContainsAny(m, "\r\n") {
		return fmt.Errorf("native provider role model: invalid model %q for %s/%s", model, p, r)
	}
	if m == "" {
		if c.NativeProviderRoleModels != nil {
			delete(c.NativeProviderRoleModels[p], r)
			if len(c.NativeProviderRoleModels[p]) == 0 {
				delete(c.NativeProviderRoleModels, p)
			}
			if len(c.NativeProviderRoleModels) == 0 {
				c.NativeProviderRoleModels = nil
			}
		}
		return nil
	}
	if c.NativeProviderRoleModels == nil {
		c.NativeProviderRoleModels = make(map[string]map[string]string)
	}
	if c.NativeProviderRoleModels[p] == nil {
		c.NativeProviderRoleModels[p] = make(map[string]string)
	}
	c.NativeProviderRoleModels[p][r] = m
	return nil
}

// lookupProviderRoleModel resolves an explicit per-provider override for (agentID, role),
// normalizing casing/whitespace and matching "claude" <-> "claude-code" aliases.
func lookupProviderRoleModel(perProvider map[string]map[string]string, agentID, role string) string {
	if len(perProvider) == 0 {
		return ""
	}
	agent := strings.ToLower(strings.TrimSpace(agentID))
	r := strings.ToLower(strings.TrimSpace(role))
	if agent == "" || r == "" {
		return ""
	}
	candidates := []string{agent}
	if agent == "claude-code" {
		candidates = append(candidates, "claude")
	} else if agent == "claude" {
		candidates = append(candidates, "claude-code")
	}
	for _, cand := range candidates {
		if roles, ok := perProvider[cand]; ok {
			if val := strings.TrimSpace(roles[r]); val != "" {
				return val
			}
		}
		// Fallback scan in case caller supplied un-normalized keys directly in a map literal.
		for k, roles := range perProvider {
			if strings.ToLower(strings.TrimSpace(k)) != cand {
				continue
			}
			for rk, rv := range roles {
				if strings.ToLower(strings.TrimSpace(rk)) == r {
					if val := strings.TrimSpace(rv); val != "" {
						return val
					}
				}
			}
		}
	}
	return ""
}

// ResolveProviderNativeModel resolves the effective native model for (agentID, role),
// checking perProvider[agentID][role] first (resolving tier aliases or returning explicit
// model IDs directly) and falling back to globalTiers[role] / DefaultNativeRoleModels().
func ResolveProviderNativeModel(agentID, role string, perProvider map[string]map[string]string, globalTiers map[string]string) string {
	if val := lookupProviderRoleModel(perProvider, agentID, role); val != "" {
		return ResolveNativeModel(agentID, val)
	}
	r := strings.ToLower(strings.TrimSpace(role))
	if r == "" {
		return ""
	}
	effective := (&Config{NativeRoleModels: globalTiers}).EffectiveNativeRoleModels()
	return ResolveNativeModel(agentID, effective[r])
}

// RenderNativeRoleModelsSection renders the per-role native subagent model
// table resolved for agentID inside managed operating instructions.
func RenderNativeRoleModelsSection(agentID string, m map[string]string) string {
	return RenderNativeRoleModelsSectionForProvider(agentID, nil, m)
}

// RenderNativeRoleModelsSectionForProvider renders the per-role native subagent
// model table resolved for agentID, consulting perProvider overrides first and
// falling back to globalTiers / DefaultNativeRoleModels().
func RenderNativeRoleModelsSectionForProvider(agentID string, perProvider map[string]map[string]string, globalTiers map[string]string) string {
	effective := (&Config{NativeRoleModels: globalTiers}).EffectiveNativeRoleModels()
	ordered := orderedNativeRoleModelRoles(effective)

	var b strings.Builder
	b.WriteString("## Modelos por Rol para Subagentes Nativos\n\n")
	b.WriteString("Cuando el orquestador invoque un subagente nativo, debe pasar el tier o modelo configurado para su rol:\n\n")
	b.WriteString("| Rol | Tier | Modelo resuelto |\n|---|---|---|\n")
	for _, role := range ordered {
		configured := lookupProviderRoleModel(perProvider, agentID, role)
		if configured == "" {
			configured = effective[role]
		}
		resolved := ResolveProviderNativeModel(agentID, role, perProvider, globalTiers)
		fmt.Fprintf(&b, "| %s | `%s` | `%s` |\n", role, configured, resolved)
	}
	return b.String()
}

func orderedNativeRoleModelRoles(effective map[string]string) []string {
	ordered := make([]string, 0, len(effective))
	seen := make(map[string]bool, len(effective))
	for _, role := range NativeRoleModelRoles {
		if _, ok := effective[role]; ok {
			ordered = append(ordered, role)
			seen[role] = true
		}
	}
	var extras []string
	for role := range effective {
		if !seen[role] {
			extras = append(extras, role)
		}
	}
	sort.Strings(extras)
	return append(ordered, extras...)
}
