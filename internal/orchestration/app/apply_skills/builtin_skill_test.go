package apply_skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// TestTheApplyPublishesTheBuiltinSkillWithoutInstallingIt pins that the
// skill that travels inside the binary is published to the canonical layer
// and to the agent, without the person installing anything first.
func TestTheApplyPublishesTheBuiltinSkillWithoutInstallingIt(t *testing.T) {
	home := t.TempDir()

	var skill governance.Skill
	for _, s := range governance.BuiltinSkills() {
		if s.ID == "pandorx" {
			skill = s
		}
	}
	if skill.ID == "" {
		t.Fatal("the catalog does not offer the pandorx skill")
	}

	manifest := testManifest([]agents.AgentID{agents.AgentClaude}, nil, []string{"pandorx"})
	service := newTestService(t, home, nil, manifest, []governance.Skill{skill}, nil)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Skipped) != 0 {
		t.Fatalf("the apply skipped something: %+v", report.Skipped)
	}

	// The canonical body, written from the body inside the binary.
	canonical := filepath.Join(home, ".agents", "skills", "pandorx", "SKILL.md")
	body, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatalf("the canonical body of the builtin skill was not written: %v", err)
	}
	if !strings.Contains(string(body), "name: pandorx") {
		t.Errorf("the canonical body has no frontmatter:\n%s", body)
	}

	for _, instruction := range []string{"Decisiones del orquestador", "600 líneas", "awaiting_review_approval", "pandorx pdd pr-size"} {
		if !strings.Contains(string(body), instruction) {
			t.Errorf("published skill is missing %q", instruction)
		}
	}

	for _, name := range []string{"native-fallback.md", "worktrees.md", "scaffold.md"} {
		rel := "references/" + name
		if !strings.Contains(string(body), rel) {
			t.Fatalf("missing reference %s", rel)
		}
		data, err := os.ReadFile(filepath.Join(filepath.Dir(canonical), rel))
		if err != nil || len(data) == 0 {
			t.Fatalf("unavailable reference %s: %v", rel, err)
		}
	}

	// The body is the one inside the binary, byte for byte.
	embedded, ok := governance.BuiltinSkillBody("pandorx")
	if !ok {
		t.Fatal("the body of the pandorx skill is not in the binary")
	}
	if string(body) != string(embedded) {
		t.Error("the canonical body is not the one that travels inside the binary")
	}

	// Claude Code gets a reference to the canonical directory.
	link := filepath.Join(home, ".claude", "skills", "pandorx")
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("the reference of Claude Code was not written: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the reference of Claude Code is not a link")
	}
}

func TestRTKPublishesOnCleanHomeAndPreservesLocalEdits(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name         string
		initialLocal bool
	}{
		{"clean home", false},
		{"existing customization", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("PATH", home)
			canonical := filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")
			if tc.initialLocal {
				writeSkill(t, canonical, "rtk", "local rtk skill")
			}
			var skill governance.Skill
			for _, item := range governance.BuiltinSkills() {
				if item.ID == "rtk" {
					skill = item
					break
				}
			}
			agentIDs := []agents.AgentID{agents.AgentClaude, agents.AgentCodex}
			manifest := &fakeManifest{manifest: testManifest(agentIDs, nil, []string{"rtk"})}
			catalog := fakeCatalog{skills: []governance.Skill{skill}}
			environment := fakeEnvironment{home: home}
			apply := NewService(manifest, catalog, environment, agents.Registry())
			report, err := apply.Apply(ctx, Request{})
			if err != nil || len(report.Skipped) != 0 || len(report.Published) != len(agentIDs) {
				t.Fatalf("apply: %+v, %v", report, err)
			}
			body, err := os.ReadFile(canonical)
			if err != nil {
				t.Fatal(err)
			}
			if tc.initialLocal && !strings.Contains(string(body), "local rtk skill") ||
				!tc.initialLocal && !strings.Contains(string(body), "rtk --version") {
				t.Fatalf("wrong initial skill: %s", body)
			}
			sync := NewSyncService(manifest, catalog, environment, agents.Registry())
			if !tc.initialLocal {
				if err := os.Remove(canonical); err != nil {
					t.Fatal(err)
				}
				refreshed, err := sync.Sync(ctx, Request{})
				if err != nil || len(refreshed.Skipped) != 0 || len(refreshed.AgentsUpdated) != len(agentIDs) {
					t.Fatalf("sync without a local body: %+v, %v", refreshed, err)
				}
				restored, err := os.ReadFile(canonical)
				if err != nil || string(restored) != string(body) {
					t.Fatalf("sync did not restore the embedded body: %s, %v", restored, err)
				}
			}
			writeSkill(t, canonical, "rtk", "edited rtk skill")
			want, err := os.ReadFile(canonical)
			if err != nil {
				t.Fatal(err)
			}
			refreshed, err := sync.Sync(ctx, Request{})
			if err != nil || len(refreshed.Skipped) != 0 || len(refreshed.AgentsUpdated) != len(agentIDs) {
				t.Fatalf("sync: %+v, %v", refreshed, err)
			}
			got, err := os.ReadFile(canonical)
			if err != nil || string(got) != string(want) || manifest.manifest.Global.Canonical[0].Created {
				t.Fatalf("custom body must be preserved and treated as user-owned: %q, %v", got, err)
			}
		})
	}
}
