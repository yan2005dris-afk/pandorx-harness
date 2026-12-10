package apply_skills

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

func TestPresetRestoresRemovedSkillOnManifestFailure(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	source := filepath.Join(home, "source", "SKILL.md")
	writeSkill(t, source, "example", "fixture")
	manifest := &fakeManifest{manifest: testManifest([]agents.AgentID{agents.AgentClaude}, nil, []string{"example"})}
	catalog := fakeCatalog{skills: []governance.Skill{{ID: "example", Path: source}}}
	service := NewService(manifest, catalog, fakeEnvironment{home: home}, agents.Registry())
	if _, err := service.Apply(ctx, Request{}); err != nil {
		t.Fatal(err)
	}
	canonical := filepath.Join(home, ".agents", "skills", "example", "SKILL.md")
	link := filepath.Join(home, ".claude", "skills", "example")
	original, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatal(err)
	}
	destination, err := os.Readlink(link)
	if err != nil {
		t.Fatal(err)
	}

	service.manifest = failingMCPManifest{manifest}
	if _, err := service.Apply(ctx, Request{Preset: governance.PresetMinimal}); err == nil {
		t.Fatal("expected manifest write failure")
	}
	after, err := os.ReadFile(canonical)
	if err != nil || string(after) != string(original) {
		t.Fatalf("canonical body was not restored: %q, %v", after, err)
	}
	got, err := os.Readlink(link)
	if err != nil || got != destination {
		t.Fatalf("symlink was not restored: %q, %v", got, err)
	}
	if len(manifest.manifest.Global.Targets.Skills) != 1 || len(manifest.manifest.Global.Published[agents.AgentClaude].Skills) != 1 {
		t.Fatal("failed apply changed the recorded selection or publication")
	}
}
