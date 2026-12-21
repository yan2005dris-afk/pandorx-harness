package capabilities

import (
	"slices"
	"sort"
	"testing"
)

func TestCapabilityPresetComposition(t *testing.T) {
	// The person's catalog, with a stale entry of Pandorx's own retired server:
	// no preset may choose it.
	servers := []MCPServer{{ID: "pandorx"}, {ID: "engram"}, {ID: "context7"},
		{ID: "dbhub"}, {ID: "codegraph"}, {ID: "codebase-memory"}}
	skills := BuiltinSkills()
	coreSkills := []string{"rtk", "pandorx:delegate", "pandorx:status", "pandorx:search", "pandorx:sync", "pandorx:init"}
	for _, tc := range []struct {
		name        string
		mcp, skills []string
	}{
		{"minimal", []string{}, coreSkills},
		{"frontend-ui", []string{"context7"}, append(slices.Clone(coreSkills), "impeccable", "better-ui")},
		{"backend-db", []string{"dbhub", "codegraph", "context7"}, coreSkills},
	} {
		t.Run(tc.name, func(t *testing.T) {
			preset, err := ParseCapabilityPreset(tc.name)
			if err != nil {
				t.Fatal(err)
			}
			got := preset.Resolve(servers, skills)
			wantMCP, wantSkills := slices.Clone(tc.mcp), slices.Clone(tc.skills)
			sort.Strings(wantMCP)
			sort.Strings(wantSkills)
			sort.Strings(got.MCPServers)
			sort.Strings(got.Skills)
			if !slices.Equal(got.MCPServers, wantMCP) || !slices.Equal(got.Skills, wantSkills) {
				t.Fatalf("got %+v, want MCP %v and skills %v", got, wantMCP, wantSkills)
			}
		})
	}
}

func TestCapabilityPresetUsesEffectiveCatalogFlags(t *testing.T) {
	servers := []MCPServer{{ID: "custom", Recommended: true}, {ID: "pandorx"}}
	skills := []Skill{{ID: "local"}, {ID: "rtk", Recommended: true}, {ID: "rtk", Recommended: true}}
	recommended := PresetRecommended.Resolve(servers, skills)
	if !slices.Equal(recommended.MCPServers, []string{"custom"}) || !slices.Equal(recommended.Skills, []string{"rtk"}) {
		t.Fatalf("recommended: %+v", recommended)
	}
	full := PresetFull.Resolve(servers, skills)
	if !slices.Equal(full.MCPServers, []string{"custom", "pandorx"}) || !slices.Equal(full.Skills, []string{"local", "rtk"}) {
		t.Fatalf("full: %+v", full)
	}
}
