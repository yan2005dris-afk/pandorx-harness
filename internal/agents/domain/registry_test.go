package domain_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

	"github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
	"github.com/yan2005dris-afk/pandorx/internal/agents/adapters/host"
	"github.com/yan2005dris-afk/pandorx/internal/agents/app/detect_agents"
)

func TestRegistryContents(t *testing.T) {
	registry := agents.Registry()

	want := []agents.AgentID{
		agents.AgentClaude,
		agents.AgentCodex,
		agents.AgentAntigravity,
		agents.AgentMCode,
		agents.AgentOpenCode,
		agents.AgentJunie,
	}
	if len(registry) != len(want) {
		t.Fatalf("registry has %d agents, want %d", len(registry), len(want))
	}
	for i, id := range want {
		if registry[i].ID != id {
			t.Errorf("registry[%d].ID = %q, want %q", i, registry[i].ID, id)
		}
		if registry[i].DisplayName == "" {
			t.Errorf("registry[%d] has no display name", i)
		}
		if len(registry[i].Binaries) == 0 {
			t.Errorf("registry[%d] has no binaries", i)
		}
	}
}

// TestRegistryExactLocations pins the real configuration contract of each
// agent. The assertion is on the exact set, so removing a location fails.
func TestRegistryExactLocations(t *testing.T) {
	cases := []struct {
		agent    agents.AgentID
		binary   string
		paths    []string
		readOnly []string
	}{
		{
			agent:  agents.AgentClaude,
			binary: "claude",
			paths: []string{
				"~/.claude/settings.json",
				"{project}/.claude/settings.json",
				"{project}/.claude/settings.local.json",
				"{project}/.mcp.json",
				"{project}/CLAUDE.md",
				"{project}/.claude/CLAUDE.md",
				"~/.claude/CLAUDE.md",
				"~/.claude/keybindings.json",
				"~/.claude/skills",
				"~/.claude/agents",
				"~/.claude/commands",
				"~/.claude/hooks",
				"~/.claude/plugins",
				"~/.claude/rules",
				"~/.claude/output-styles",
				"~/.claude/themes",
				"~/.claude/workflows",
				"~/.claude/agent-memory",
				"{project}/.claude/skills",
				"{project}/.claude/agents",
				"{project}/.claude/commands",
				"{project}/.claude/rules",
				"{project}/.claude/output-styles",
				"{project}/.claude/workflows",
				"{project}/.claude/agent-memory",
				"~/.config/Claude/claude_desktop_config.json",
			},
			readOnly: []string{
				"~/.claude.json",
				"~/.claude/.credentials.json",
				"~/.claude/projects",
			},
		},
		{
			agent:  agents.AgentCodex,
			binary: "codex",
			paths: []string{
				"~/.codex/config.toml",
				"{project}/.codex/config.toml",
				"~/.codex/AGENTS.md",
				"{project}/AGENTS.md",
				"~/.codex/agents",
				"{project}/.codex/agents",
				"~/.codex/skills",
				"~/.agents/skills",
				"{project}/.agents/skills",
				"~/.codex/rules",
				"{project}/.codex/rules",
				"~/.codex/plugins",
				"~/.codex/hooks.json",
				"{project}/.codex/hooks.json",
			},
			readOnly: []string{
				"~/.codex/auth.json",
				"~/.codex/history.jsonl",
				"~/.codex/sessions",
				"~/.codex/models_cache.json",
			},
		},
		{
			agent:  agents.AgentAntigravity,
			binary: "agy",
			paths: []string{
				"~/.gemini/antigravity-cli/settings.json",
				"~/.gemini/antigravity-cli/keybindings.json",
				"~/.gemini/antigravity-cli/hooks.json",
				"~/.gemini/antigravity-cli/plugins",
				"~/.gemini/antigravity-cli/mcp_config.json",
				"~/.gemini/config/mcp_config.json",
				"~/.gemini/config/skills",
				"~/.gemini/config/skills.json",
				"~/.gemini/config/plugins",
				"~/.gemini/config/hooks.json",
				"{project}/.agents/mcp_config.json",
				"{project}/.agents/skills",
				"{project}/.agents/agents",
				"{project}/.agents/rules",
				"{project}/.agents/hooks.json",
				"{project}/.agents/plugins",
			},
			readOnly: []string{
				"~/.gemini/antigravity-cli/history.jsonl",
				"~/.gemini/antigravity-ide",
			},
		},
		{
			agent:  agents.AgentMCode,
			binary: "mcode",
			paths: []string{
				"~/.agents/skills",
				"~/.minimax/mcp.json",
				"~/.minimax/skills",
				"~/.minimax/agents",
				"~/.minimax/plugins",
				"{project}/.mcp.json",
				"{project}/.minimax/skills",
				"{project}/.agents/skills",
				"{project}/AGENTS.md",
			},
			readOnly: []string{
				"~/.minimax/config.yaml",
				"~/.minimax/permission.json",
				"~/.minimax/preferences/mcode-region.json",
				"~/.minimax/integrations",
				"~/.minimax/.builtin-skills",
				"~/.minimax/auth",
				"~/.minimax/v2",
				"~/.minimax/background-tasks",
				"~/.minimax/cache",
			},
		},
		{
			agent:  agents.AgentOpenCode,
			binary: "opencode",
			paths: []string{
				"~/.config/opencode/opencode.json",
				"~/.config/opencode/tui.json",
				"~/.config/opencode/skills",
				"~/.config/opencode/agents",
				"~/.agents/skills",
				"{project}/opencode.json",
				"{project}/.opencode/skills",
				"{project}/.agents/skills",
				"{project}/AGENTS.md",
			},
		},
		{
			agent:  agents.AgentJunie,
			binary: "junie",
			paths: []string{
				"~/.junie/config.json",
				"{project}/.junie/config.json",
				"~/.junie/mcp/mcp.json",
				"{project}/.junie/mcp/mcp.json",
				"~/.junie/skills",
				"{project}/.junie/skills",
				"~/.junie/agents",
				"{project}/.junie/agents",
				"~/.junie/commands",
				"{project}/.junie/commands",
				"~/.agents/skills",
				"{project}/.agents/skills",
				"{project}/.junie/guidelines.md",
				"{project}/AGENTS.md",
			},
			readOnly: []string{
				"~/.junie/allowlist.json",
				"~/.junie/sandbox.json",
				"~/.junie/logs",
			},
		},
	}

	registry := agents.Registry()
	for _, tc := range cases {
		t.Run(string(tc.agent), func(t *testing.T) {
			d, ok := findDescriptor(registry, tc.agent)
			if !ok {
				t.Fatalf("agent %q missing from the registry", tc.agent)
			}

			if len(d.Binaries) != 1 || d.Binaries[0] != tc.binary {
				t.Errorf("binaries = %v, want exactly [%q]", d.Binaries, tc.binary)
			}

			got := map[string]bool{}
			for _, loc := range d.Locations {
				got[loc.Path] = true
			}

			for _, want := range append(append([]string{}, tc.paths...), tc.readOnly...) {
				if !got[want] {
					t.Errorf("missing location %q", want)
				}
				delete(got, want)
			}
			for extra := range got {
				t.Errorf("unexpected location %q", extra)
			}
		})
	}
}

// TestRegistryMCodeLocationPolicy pins the write policy of every MiniMax Code
// location. The policy is the safety contract of the slice: a location that
// carries credentials is never a write target, and the permission policy of
// the agent is never touched.
func TestRegistryMCodeLocationPolicy(t *testing.T) {
	type policy struct {
		kind     agents.LocationKind
		writable bool
	}

	want := map[string]policy{
		"~/.agents/skills":                         {agents.LocationDirectory, true},
		"~/.minimax/mcp.json":                      {agents.LocationConfig, true},
		"~/.minimax/skills":                        {agents.LocationDirectory, true},
		"~/.minimax/agents":                        {agents.LocationDirectory, true},
		"~/.minimax/plugins":                       {agents.LocationDirectory, true},
		"{project}/.mcp.json":                      {agents.LocationConfig, true},
		"{project}/.minimax/skills":                {agents.LocationDirectory, true},
		"{project}/.agents/skills":                 {agents.LocationDirectory, true},
		"{project}/AGENTS.md":                      {agents.LocationConfig, true},
		"~/.minimax/config.yaml":                   {agents.LocationState, false},
		"~/.minimax/permission.json":               {agents.LocationConfig, false},
		"~/.minimax/preferences/mcode-region.json": {agents.LocationConfig, false},
		"~/.minimax/integrations":                  {agents.LocationDirectory, false},
		"~/.minimax/.builtin-skills":               {agents.LocationDirectory, false},
		"~/.minimax/auth":                          {agents.LocationState, false},
		"~/.minimax/v2":                            {agents.LocationState, false},
		"~/.minimax/background-tasks":              {agents.LocationState, false},
		"~/.minimax/cache":                         {agents.LocationState, false},
	}

	var d *agents.Descriptor
	registry := agents.Registry()
	for i := range registry {
		if registry[i].ID == agents.AgentMCode {
			d = &registry[i]
			break
		}
	}
	if d == nil {
		t.Fatalf("agent %q missing from the registry", agents.AgentMCode)
	}
	if d.DisplayName != "MiniMax Code" {
		t.Errorf("display name = %q, want %q", d.DisplayName, "MiniMax Code")
	}
	if d.Root.Default != "~/.minimax" {
		t.Errorf("root default = %q, want %q", d.Root.Default, "~/.minimax")
	}
	if len(d.Locations) != len(want) {
		t.Errorf("mcode has %d locations, want %d", len(d.Locations), len(want))
	}
	for _, loc := range d.Locations {
		w, ok := want[loc.Path]
		if !ok {
			t.Errorf("unexpected location %q", loc.Path)
			continue
		}
		if loc.Kind != w.kind {
			t.Errorf("location %q kind = %q, want %q", loc.Path, loc.Kind, w.kind)
		}
		if loc.Writable != w.writable {
			t.Errorf("location %q writable = %v, want %v", loc.Path, loc.Writable, w.writable)
		}
		if loc.Purpose == "" {
			t.Errorf("location %q has no purpose", loc.Path)
		}
	}
}

// TestRegistryConfigRootRelocation pins that an agent whose configuration
// root can be relocated by an environment variable declares that variable.
// A machine that relocates the root would otherwise report every location as
// absent, which is a false negative about where the agent actually keeps its
// config.
//
// The assertion goes from the agent to the registry, and not the other way
// around: a test that walks the registry and only checks the agents it
// happens to find passes vacuously when the agent is missing from the
// registry, which is exactly the regression it has to catch.
func TestRegistryConfigRootRelocation(t *testing.T) {
	cases := map[agents.AgentID]string{
		agents.AgentClaude:   "CLAUDE_CONFIG_DIR",
		agents.AgentCodex:    "CODEX_HOME",
		agents.AgentMCode:    "MINIMAX_DATA_DIR",
		agents.AgentOpenCode: "OPENCODE_CONFIG_DIR",
		agents.AgentJunie:    "JUNIE_HOME",
	}

	registry := agents.Registry()
	for id, want := range cases {
		d, ok := findDescriptor(registry, id)
		if !ok {
			t.Errorf("agent %q is missing from the registry", id)
			continue
		}
		if d.Root.EnvVar != want {
			t.Errorf("agent %q root env var = %q, want %q", id, d.Root.EnvVar, want)
		}
		if d.Root.Default == "" {
			t.Errorf("agent %q has no default root", id)
		}
	}
}

// TestMCodeLocationsFollowTheRelocatedDataDir proves that a machine keeping
// its MiniMax Code data somewhere else is inspected there, and not in the
// default root. The relocation matches on a path boundary, so the project
// scope stays where the project is.
func TestMCodeLocationsFollowTheRelocatedDataDir(t *testing.T) {
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	t.Run("the default root is used when the variable is unset", func(t *testing.T) {
		t.Setenv("MINIMAX_DATA_DIR", "")

		got := mcodeLocations(t, project)

		want := filepath.Join(home, ".minimax", "skills")
		if got["~/.minimax/skills"] != want {
			t.Errorf("skills = %q, want %q", got["~/.minimax/skills"], want)
		}
	})

	t.Run("a relocated root moves the locations under it", func(t *testing.T) {
		relocated := t.TempDir()
		t.Setenv("MINIMAX_DATA_DIR", relocated)

		got := mcodeLocations(t, project)

		if want := filepath.Join(relocated, "skills"); got["~/.minimax/skills"] != want {
			t.Errorf("skills = %q, want %q", got["~/.minimax/skills"], want)
		}
		if want := filepath.Join(relocated, "mcp.json"); got["~/.minimax/mcp.json"] != want {
			t.Errorf("mcp.json = %q, want %q", got["~/.minimax/mcp.json"], want)
		}
		if want := filepath.Join(relocated, "preferences", "mcode-region.json"); got["~/.minimax/preferences/mcode-region.json"] != want {
			t.Errorf("region = %q, want %q", got["~/.minimax/preferences/mcode-region.json"], want)
		}
	})

	t.Run("the project scope does not move with the root", func(t *testing.T) {
		relocated := t.TempDir()
		t.Setenv("MINIMAX_DATA_DIR", relocated)

		got := mcodeLocations(t, project)

		want := filepath.Join(project, ".mcp.json")
		if got["{project}/.mcp.json"] != want {
			t.Errorf("project mcp.json = %q, want %q", got["{project}/.mcp.json"], want)
		}
	})

	t.Run("a trailing separator does not double it", func(t *testing.T) {
		relocated := t.TempDir()
		t.Setenv("MINIMAX_DATA_DIR", relocated+string(filepath.Separator))

		got := mcodeLocations(t, project)

		if want := filepath.Join(relocated, "skills"); got["~/.minimax/skills"] != want {
			t.Errorf("skills = %q, want %q", got["~/.minimax/skills"], want)
		}
	})
}

// TestMCodeManagedStateIsReadFromTheManifest proves that the managed-state
// manifest can name MiniMax Code, the same way it names the other agents.
func TestMCodeManagedStateIsReadFromTheManifest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	dir := filepath.Join(home, ".pandorx", "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	payload := `{"agents":{"mcode":true}}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(payload), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}

	svc := detect_agents.NewService(host.NewEnvironmentHost(), fs.NewManifestStoreFS(), agents.Registry(), t.TempDir())
	detections, err := svc.DetectInstalledAgents(context.Background(), []agents.AgentID{agents.AgentMCode})
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(detections) != 1 {
		t.Fatalf("detections = %d, want 1", len(detections))
	}
	if detections[0].Managed == nil {
		t.Fatal("the managed state is unknown, want a known state")
	}
	if !*detections[0].Managed {
		t.Error("mcode is not managed, want managed")
	}
}

// mcodeLocations detects the MiniMax Code locations and returns them by the
// path the registry declares, so a test can assert on the resolved path of
// one location without repeating the whole set.
//
// The service resolves the locations in the order the descriptor declares
// them, so the declared path and the resolved path are paired by index.
func mcodeLocations(t *testing.T, project string) map[string]string {
	t.Helper()

	registry := agents.Registry()
	d, ok := findDescriptor(registry, agents.AgentMCode)
	if !ok {
		t.Fatalf("agent %q missing from the registry", agents.AgentMCode)
	}

	svc := detect_agents.NewService(host.NewEnvironmentHost(), fs.NewManifestStoreFS(), registry, project)
	detections, err := svc.DetectInstalledAgents(context.Background(), []agents.AgentID{agents.AgentMCode})
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(detections) != 1 {
		t.Fatalf("detections = %d, want 1", len(detections))
	}
	if len(detections[0].Locations) != len(d.Locations) {
		t.Fatalf("detected %d locations, want %d", len(detections[0].Locations), len(d.Locations))
	}

	out := map[string]string{}
	for i, loc := range detections[0].Locations {
		out[d.Locations[i].Path] = loc.Path
	}
	return out
}

// findDescriptor returns the descriptor of an agent in the registry.
func findDescriptor(registry []agents.Descriptor, id agents.AgentID) (agents.Descriptor, bool) {
	for _, d := range registry {
		if d.ID == id {
			return d, true
		}
	}
	return agents.Descriptor{}, false
}

// TestRegistryNeverWritesStateLocations is a safety invariant expressed with
// the semantic kind: a location that holds session state or credentials must
// never be offered as a write target, whatever it is named.
func TestRegistryNeverWritesStateLocations(t *testing.T) {
	for _, d := range agents.Registry() {
		for _, loc := range d.Locations {
			if loc.Kind == agents.LocationState && loc.Writable {
				t.Errorf("agent %q marks state location %q as writable", d.ID, loc.Path)
			}
		}
	}
}

// TestRegistryCoversProjectScope pins that every agent exposes a project
// level location, so the apply slice can decide the scope with evidence.
func TestRegistryCoversProjectScope(t *testing.T) {
	for _, d := range agents.Registry() {
		var hasProject bool
		for _, loc := range d.Locations {
			if strings.HasPrefix(loc.Path, "{project}") {
				hasProject = true
				break
			}
		}
		if !hasProject {
			t.Errorf("agent %q exposes no project level location", d.ID)
		}
	}
}
