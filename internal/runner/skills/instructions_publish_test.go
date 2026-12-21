package skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/agents"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
	"github.com/yan2005dris-afk/pandorx/internal/config"
)

func TestPublishOperatingInstructionsAntigravity(t *testing.T) {
	temp := t.TempDir()
	env := fakeEnvironment{home: temp}

	// Setup antigravity directory
	mcpDir := filepath.Join(temp, ".gemini", "antigravity-cli", "mcp", "pandorx")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatalf("mkdir mcpDir: %v", err)
	}

	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentAntigravity},
					Roles:      []string{"implementer"},
					MCPServers: []string{"pandorx"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []capabilities.MCPServer{
			{ID: "pandorx", Command: []string{"pandorx", "mcp"}},
		},
		roles: []capabilities.AgentProfile{
			{ID: "implementer", MCPServerIDs: []string{"pandorx"}},
		},
	}
	agentReg := agents.Registry()

	service := NewService(manifest, catalog, env, agentReg)
	req := Request{
		Scopes:     []Scope{ScopeMachine},
		ProjectDir: t.TempDir(),
	}

	report, err := service.Apply(context.Background(), req)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	rolePath := filepath.Join(req.ProjectDir, ".agents", "agents", "implementer.md")
	if _, err := os.Stat(rolePath); err != nil {
		t.Fatalf("role was not published under the project root: %v", err)
	}

	// Pandorx is CLI-only: the instructions file that lived next to its MCP
	// server is not written; Antigravity reads them from GEMINI.md below.
	if _, err := os.Stat(filepath.Join(mcpDir, "instructions.md")); !os.IsNotExist(err) {
		t.Fatalf("the MCP instructions file must not be written (err=%v, report: %+v)", err, report)
	}

	// Verify GEMINI.md was written to ~/.gemini/config/GEMINI.md with managed block
	geminiPath := filepath.Join(temp, ".gemini", "config", "GEMINI.md")
	geminiData, err := os.ReadFile(geminiPath)
	if err != nil {
		t.Fatalf("GEMINI.md not written: %v (report: %+v)", err, report)
	}
	geminiContent := string(geminiData)
	if !strings.Contains(geminiContent, "<!-- pandorx:instructions:start -->") || !strings.Contains(geminiContent, "<!-- pandorx:instructions:end -->") {
		t.Errorf("GEMINI.md missing managed markers: %s", geminiContent)
	}
	if !strings.Contains(geminiContent, "Guía Operativa de Pandorx") {
		t.Errorf("GEMINI.md missing operating guide: %s", geminiContent)
	}
}

func TestPublishOperatingInstructionsClaude(t *testing.T) {
	temp := t.TempDir()
	env := fakeEnvironment{home: temp}

	// Setup claude directory with existing user instructions
	claudeDir := filepath.Join(temp, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatalf("mkdir claudeDir: %v", err)
	}
	userInstructions := "# Human Instructions\n\nAlways use tabs.\n"
	claudePath := filepath.Join(claudeDir, "CLAUDE.md")
	if err := os.WriteFile(claudePath, []byte(userInstructions), 0o644); err != nil {
		t.Fatalf("write user instructions: %v", err)
	}

	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentClaude},
					MCPServers: []string{"pandorx"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []capabilities.MCPServer{
			{ID: "pandorx", Command: []string{"pandorx", "mcp"}},
		},
	}
	agentReg := agents.Registry()

	service := NewService(manifest, catalog, env, agentReg)
	req := Request{Scopes: []Scope{ScopeMachine}}

	_, err := service.Apply(context.Background(), req)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	data, err := os.ReadFile(claudePath)
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
	}
	content := string(data)

	// Preserves user instructions
	if !strings.Contains(content, "# Human Instructions") || !strings.Contains(content, "Always use tabs.") {
		t.Errorf("lost human instructions: %s", content)
	}
	// Injects managed block
	if !strings.Contains(content, "<!-- pandorx:instructions:start -->") || !strings.Contains(content, "<!-- pandorx:instructions:end -->") {
		t.Errorf("missing managed markers: %s", content)
	}
	if !strings.Contains(content, "Guía Operativa de Pandorx") {
		t.Errorf("missing operating guide: %s", content)
	}
}

func TestPublishOperatingInstructionsOpenCode(t *testing.T) {
	temp := t.TempDir()
	env := fakeEnvironment{home: temp}

	// The registry root of OpenCode is ~/.config/opencode.
	openCodeDir := filepath.Join(temp, ".config", "opencode")
	if err := os.MkdirAll(openCodeDir, 0o755); err != nil {
		t.Fatalf("mkdir openCodeDir: %v", err)
	}
	userInstructions := "# Human Instructions\n\nAlways use tabs.\n"
	openCodePath := filepath.Join(openCodeDir, "AGENTS.md")
	if err := os.WriteFile(openCodePath, []byte(userInstructions), 0o644); err != nil {
		t.Fatalf("write user instructions: %v", err)
	}

	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents:     []agents.AgentID{agents.AgentOpenCode},
					MCPServers: []string{"pandorx"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		servers: []capabilities.MCPServer{
			{ID: "pandorx", Command: []string{"pandorx", "mcp"}},
		},
	}
	agentReg := agents.Registry()

	service := NewService(manifest, catalog, env, agentReg)
	req := Request{Scopes: []Scope{ScopeMachine}}

	if _, err := service.Apply(context.Background(), req); err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	data, err := os.ReadFile(openCodePath)
	if err != nil {
		t.Fatalf("read AGENTS.md: %v", err)
	}
	content := string(data)

	// Preserves user instructions
	if !strings.Contains(content, "# Human Instructions") || !strings.Contains(content, "Always use tabs.") {
		t.Errorf("lost human instructions: %s", content)
	}
	// Injects managed block
	if !strings.Contains(content, "<!-- pandorx:instructions:start -->") || !strings.Contains(content, "<!-- pandorx:instructions:end -->") {
		t.Errorf("missing managed markers: %s", content)
	}
	if !strings.Contains(content, "Guía Operativa de Pandorx") {
		t.Errorf("missing operating guide: %s", content)
	}
}

func TestEnsureCanonicalLayerExists(t *testing.T) {
	temp := t.TempDir()
	env := fakeEnvironment{home: temp}

	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents: []agents.AgentID{agents.AgentClaude},
					Skills: []string{"pandorx"},
				},
			},
		},
	}
	catalog := fakeCatalog{
		skills: []capabilities.Skill{
			{ID: "pandorx", Source: "builtin:pandorx"},
		},
	}
	agentReg := agents.Registry()

	service := NewService(manifest, catalog, env, agentReg)
	req := Request{Scopes: []Scope{ScopeMachine}}

	_, err := service.Apply(context.Background(), req)
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	canonicalSkill := filepath.Join(temp, ".agents", "skills", "pandorx", "SKILL.md")
	if _, err := os.Stat(canonicalSkill); err != nil {
		t.Fatalf("canonical skill not written to disk: %v", err)
	}
}

func TestPublishOperatingInstructionsIncludesNativeRoleModelsTable(t *testing.T) {
	tests := []struct {
		name             string
		agentID          agents.AgentID
		setupDir         func(home string) string
		nativeRoleModels map[string]string
		wantRows         []string
	}{
		{
			name:    "antigravity defaults",
			agentID: agents.AgentAntigravity,
			setupDir: func(home string) string {
				_ = os.MkdirAll(filepath.Join(home, ".gemini", "config"), 0o755)
				return filepath.Join(home, ".gemini", "config", "GEMINI.md")
			},
			wantRows: []string{
				"## Modelos por Rol para Subagentes Nativos",
				"| researcher | `lite` | `flash_lite` |",
				"| implementer | `fast` | `flash` |",
				"| reviewer | `reasoning` | `pro` |",
				"| orchestrator | `inherit` | `inherit` |",
			},
		},
		{
			name:    "claude custom overrides",
			agentID: agents.AgentClaude,
			setupDir: func(home string) string {
				_ = os.MkdirAll(filepath.Join(home, ".claude"), 0o755)
				return filepath.Join(home, ".claude", "CLAUDE.md")
			},
			nativeRoleModels: map[string]string{
				"researcher":  config.NativeTierFast,
				"implementer": config.NativeTierReasoning,
			},
			wantRows: []string{
				"## Modelos por Rol para Subagentes Nativos",
				"| researcher | `fast` | `sonnet` |",
				"| implementer | `reasoning` | `opus` |",
				"| reviewer | `reasoning` | `opus` |",
				"| orchestrator | `inherit` | `inherit` |",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			targetPath := tt.setupDir(home)
			manifest := &fakeManifest{
				manifest: agents.Manifest{
					Global: agents.ManifestScope{
						Targets: agents.ManifestTargets{
							Agents: []agents.AgentID{tt.agentID},
						},
					},
				},
			}
			service := NewService(manifest, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())
			if _, err := service.Apply(context.Background(), Request{
				Scopes:           []Scope{ScopeMachine},
				NativeRoleModels: tt.nativeRoleModels,
			}); err != nil {
				t.Fatalf("apply failed: %v", err)
			}

			data, err := os.ReadFile(targetPath)
			if err != nil {
				t.Fatalf("read %s: %v", targetPath, err)
			}
			content := string(data)
			start := strings.Index(content, "<!-- pandorx:instructions:start -->")
			end := strings.Index(content, "<!-- pandorx:instructions:end -->")
			if start == -1 || end == -1 || end <= start {
				t.Fatalf("missing managed block markers:\n%s", content)
			}
			block := content[start:end]
			for _, want := range tt.wantRows {
				if !strings.Contains(block, want) {
					t.Fatalf("managed block missing %q:\n%s", want, block)
				}
			}
		})
	}
}

func TestPublishOperatingInstructionsPrefersNativeProviderRoleModels(t *testing.T) {
	home := t.TempDir()
	claudeDir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := &fakeManifest{
		manifest: agents.Manifest{
			Global: agents.ManifestScope{
				Targets: agents.ManifestTargets{
					Agents: []agents.AgentID{agents.AgentClaude},
				},
			},
		},
	}
	service := NewService(manifest, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())
	if _, err := service.Apply(context.Background(), Request{
		Scopes:           []Scope{ScopeMachine},
		NativeRoleModels: map[string]string{"implementer": config.NativeTierFast},
		NativeProviderRoleModels: map[string]map[string]string{
			"claude": {"implementer": "claude-sonnet-4-6"},
		},
	}); err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(claudeDir, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "| implementer | `claude-sonnet-4-6` | `claude-sonnet-4-6` |") {
		t.Fatalf("expected per-provider override row in CLAUDE.md, got:\n%s", content)
	}
	if !strings.Contains(content, "| researcher | `lite` | `haiku` |") {
		t.Fatalf("expected fallback researcher row in CLAUDE.md, got:\n%s", content)
	}
}
