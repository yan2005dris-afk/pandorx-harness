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

func TestTheApplyPublishesRolesIntoChosenAgentHomes(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentCodex},
		[]string{"orchestrator", "implementer", "reviewer"},
		nil,
	)

	service := newTestService(t, home, nil, manifest, nil, capabilities.BuiltinRoles())

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	if len(report.PublishedRoles) != 6 {
		t.Fatalf("published roles = %d, want 6 (3 per agent)", len(report.PublishedRoles))
	}

	claudeRolesDir := filepath.Join(home, ".claude", "agents")
	for _, roleID := range []string{"orchestrator", "implementer", "reviewer"} {
		path := filepath.Join(claudeRolesDir, roleID+".md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read claude role %s: %v", roleID, err)
		}
		content := string(data)
		if !strings.Contains(content, "name: "+roleID) {
			t.Errorf("claude role %s missing name frontmatter: %s", roleID, content)
		}
		if !strings.Contains(content, "Explanation:") {
			t.Errorf("claude role %s missing Explanation: %s", roleID, content)
		}
		if !strings.Contains(content, "Audience:") {
			t.Errorf("claude role %s missing Audience: %s", roleID, content)
		}
	}

	codexRolesDir := filepath.Join(home, ".codex", "agents")
	for _, roleID := range []string{"orchestrator", "implementer", "reviewer"} {
		path := filepath.Join(codexRolesDir, roleID+".toml")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read codex role %s: %v", roleID, err)
		}
		content := string(data)
		if !strings.Contains(content, `name = "`+roleID+`"`) {
			t.Errorf("codex role %s missing name in TOML: %s", roleID, content)
		}
		if !strings.Contains(content, "Explanation:") {
			t.Errorf("codex role %s missing Explanation in instructions: %s", roleID, content)
		}
		if !strings.Contains(content, "Audience:") {
			t.Errorf("codex role %s missing Audience in instructions: %s", roleID, content)
		}
	}

	storedManifest, ok, err := service.manifest.Read(context.Background())
	if err != nil || !ok {
		t.Fatalf("failed to read stored manifest: %v", err)
	}
	for _, id := range []agents.AgentID{agents.AgentClaude, agents.AgentCodex} {
		pubAgent, exists := storedManifest.Global.Published[id]
		if !exists {
			t.Fatalf("agent %s not in published manifest", id)
		}
		if len(pubAgent.Roles) != 3 {
			t.Errorf("agent %s has %d published roles in manifest, want 3", id, len(pubAgent.Roles))
		}
	}
}

func TestTheApplyRejectsAntigravityRolesWithoutProjectRoot(t *testing.T) {
	workingDir := t.TempDir()
	t.Chdir(workingDir)
	manifest := testManifest([]agents.AgentID{agents.AgentAntigravity}, []string{"implementer"}, nil)
	service := newTestService(t, t.TempDir(), nil, manifest, nil, capabilities.BuiltinRoles())

	_, err := service.Apply(context.Background(), Request{Scopes: []Scope{ScopeProject}})
	if err == nil || !strings.Contains(err.Error(), "project root is required") {
		t.Errorf("apply error = %v, want missing project root", err)
	}
	if _, err := os.Stat(filepath.Join(workingDir, ".agents")); !os.IsNotExist(err) {
		t.Errorf("working directory .agents stat error = %v, want not exist", err)
	}
}

func TestTheApplyRolesIsReversible(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentCodex},
		[]string{"orchestrator", "implementer", "reviewer"},
		nil,
	)

	service := newTestService(t, home, nil, manifest, nil, capabilities.BuiltinRoles())

	_, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	claudeFile := filepath.Join(home, ".claude", "agents", "orchestrator.md")
	codexFile := filepath.Join(home, ".codex", "agents", "orchestrator.toml")
	if _, err := os.Stat(claudeFile); err != nil {
		t.Fatalf("claude file not created before revert: %v", err)
	}
	if _, err := os.Stat(codexFile); err != nil {
		t.Fatalf("codex file not created before revert: %v", err)
	}

	revertReport, err := service.Revert(context.Background(), Request{})
	if err != nil {
		t.Fatalf("revert failed: %v", err)
	}

	if _, err := os.Stat(claudeFile); !os.IsNotExist(err) {
		t.Errorf("claude role file still exists after revert: %v", err)
	}
	if _, err := os.Stat(codexFile); !os.IsNotExist(err) {
		t.Errorf("codex role file still exists after revert: %v", err)
	}

	roleRemovals := 0
	for _, rem := range revertReport.Removed {
		if rem.Role != "" {
			roleRemovals++
		}
	}
	if roleRemovals != 6 {
		t.Errorf("removed %d roles, want 6", roleRemovals)
	}
}

func TestTheApplyRolesDoesNotDuplicateOnMultipleRuns(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude},
		[]string{"orchestrator", "implementer", "reviewer"},
		nil,
	)

	service := newTestService(t, home, nil, manifest, nil, capabilities.BuiltinRoles())

	report1, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("first apply failed: %v", err)
	}
	for _, p := range report1.PublishedRoles {
		if p.Action != ActionWritten {
			t.Errorf("first run action = %s, want %s", p.Action, ActionWritten)
		}
	}

	report2, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("second apply failed: %v", err)
	}
	for _, p := range report2.PublishedRoles {
		if p.Action != ActionUnchanged {
			t.Errorf("second run action = %s, want %s", p.Action, ActionUnchanged)
		}
	}

	claudeRolesDir := filepath.Join(home, ".claude", "agents")
	entries, err := os.ReadDir(claudeRolesDir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 3 {
		t.Errorf("expected 3 files in claude roles dir, got %d", len(entries))
	}
}

func TestPublishRolesInjectsResolvedModelFrontmatter(t *testing.T) {
	tests := []struct {
		name             string
		agentID          agents.AgentID
		nativeRoleModels map[string]string
		roleID           string
		wantModelLine    string
		wantOmitModel    bool
	}{
		{
			name:          "claude implementer defaults to sonnet",
			agentID:       agents.AgentClaude,
			roleID:        "implementer",
			wantModelLine: "model: sonnet\n",
		},
		{
			name:          "claude reviewer defaults to opus",
			agentID:       agents.AgentClaude,
			roleID:        "reviewer",
			wantModelLine: "model: opus\n",
		},
		{
			name:          "claude orchestrator inherit omits model",
			agentID:       agents.AgentClaude,
			roleID:        "orchestrator",
			wantOmitModel: true,
		},
		{
			name:             "claude override to inherit omits model",
			agentID:          agents.AgentClaude,
			nativeRoleModels: map[string]string{"implementer": config.NativeTierInherit},
			roleID:           "implementer",
			wantOmitModel:    true,
		},
		{
			name:             "antigravity override to reasoning resolves to pro",
			agentID:          agents.AgentAntigravity,
			nativeRoleModels: map[string]string{"implementer": config.NativeTierReasoning},
			roleID:           "implementer",
			wantModelLine:    "model: pro\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			projectDir := t.TempDir()
			manifest := testManifest([]agents.AgentID{tt.agentID}, []string{tt.roleID}, nil)
			service := newTestService(t, home, nil, manifest, nil, capabilities.BuiltinRoles())

			_, err := service.Apply(context.Background(), Request{
				ProjectDir:       projectDir,
				NativeRoleModels: tt.nativeRoleModels,
			})
			if err != nil {
				t.Fatalf("apply failed: %v", err)
			}

			var rolePath string
			switch tt.agentID {
			case agents.AgentClaude:
				rolePath = filepath.Join(home, ".claude", "agents", tt.roleID+".md")
			case agents.AgentAntigravity:
				rolePath = filepath.Join(projectDir, ".agents", "agents", tt.roleID+".md")
			}
			data, err := os.ReadFile(rolePath)
			if err != nil {
				t.Fatalf("read role file %s: %v", rolePath, err)
			}
			content := string(data)
			if tt.wantOmitModel {
				if strings.Contains(content, "model:") {
					t.Fatalf("expected no model frontmatter line, got:\n%s", content)
				}
				return
			}
			if !strings.Contains(content, tt.wantModelLine) {
				t.Fatalf("expected %q in frontmatter, got:\n%s", tt.wantModelLine, content)
			}
		})
	}
}

func TestPublishRolesPrefersNativeProviderRoleModels(t *testing.T) {
	home := t.TempDir()
	projectDir := t.TempDir()
	manifest := testManifest([]agents.AgentID{agents.AgentClaude, agents.AgentAntigravity}, []string{"implementer"}, nil)
	service := newTestService(t, home, nil, manifest, nil, capabilities.BuiltinRoles())

	_, err := service.Apply(context.Background(), Request{
		ProjectDir:       projectDir,
		NativeRoleModels: map[string]string{"implementer": config.NativeTierFast},
		NativeProviderRoleModels: map[string]map[string]string{
			"claude":      {"implementer": "claude-sonnet-4-6"},
			"antigravity": {"implementer": config.NativeTierReasoning},
		},
	})
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}

	claudeData, err := os.ReadFile(filepath.Join(home, ".claude", "agents", "implementer.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(claudeData), "model: claude-sonnet-4-6\n") {
		t.Fatalf("expected explicit claude model in frontmatter, got:\n%s", claudeData)
	}

	agyData, err := os.ReadFile(filepath.Join(projectDir, ".agents", "agents", "implementer.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agyData), "model: pro\n") {
		t.Fatalf("expected antigravity reasoning -> pro in frontmatter, got:\n%s", agyData)
	}
}
