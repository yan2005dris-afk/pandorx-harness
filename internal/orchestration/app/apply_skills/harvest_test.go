package apply_skills

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// fakeRegistrar is the skill catalog the harvest writes to, in memory.
type fakeRegistrar struct{ registered map[string]governance.Skill }

func (r *fakeRegistrar) ListSkills(context.Context) ([]governance.Skill, error) { return nil, nil }

func (r *fakeRegistrar) RegisterSkill(_ context.Context, s governance.Skill) error {
	r.registered[s.ID] = s
	return nil
}

func (r *fakeRegistrar) UpdateSkill(ctx context.Context, s governance.Skill) error {
	return r.RegisterSkill(ctx, s)
}

func TestHarvestHonorsTheOnlyAllowList(t *testing.T) {
	tests := []struct {
		name string
		only []string
		want []string
	}{
		{"empty means all", nil, []string{"alpha", "beta"}},
		{"one skill", []string{"alpha"}, []string{"alpha"}},
		{"both skills", []string{"alpha", "beta"}, []string{"alpha", "beta"}},
		{"unknown id", []string{"ghost"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			writeSkill(t, filepath.Join(home, ".codex", "skills", "alpha", "SKILL.md"), "alpha", "first")
			writeSkill(t, filepath.Join(home, ".codex", "skills", "beta", "SKILL.md"), "beta", "second")
			reg := &fakeRegistrar{registered: map[string]governance.Skill{}}
			service := NewService(&fakeManifest{}, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())

			report, err := service.Harvest(context.Background(), reg, HarvestRequest{Only: tc.only})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range report.Centralized {
				got = append(got, s.ID)
			}
			sort.Strings(got)
			if len(got) != len(tc.want) {
				t.Fatalf("centralized = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("centralized = %v, want %v", got, tc.want)
				}
			}
			for _, id := range []string{"alpha", "beta"} {
				_, wanted := reg.registered[id]
				_, onDisk := os.Stat(filepath.Join(home, ".agents", "skills", id, "SKILL.md"))
				inWant := false
				for _, w := range tc.want {
					inWant = inWant || w == id
				}
				if wanted != inWant || (onDisk == nil) != inWant {
					t.Errorf("%s: registered=%v on disk=%v, want %v", id, wanted, onDisk == nil, inWant)
				}
			}
		})
	}
}

func TestHarvestDryRunWritesNothing(t *testing.T) {
	home := t.TempDir()
	writeSkill(t, filepath.Join(home, ".codex", "skills", "alpha", "SKILL.md"), "alpha", "first")
	reg := &fakeRegistrar{registered: map[string]governance.Skill{}}
	service := NewService(&fakeManifest{}, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())

	report, err := service.Harvest(context.Background(), reg, HarvestRequest{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Centralized) != 1 || report.Centralized[0].Action != "would_centralize" || report.Centralized[0].Existed {
		t.Fatalf("report = %+v", report.Centralized)
	}
	if len(reg.registered) != 0 {
		t.Error("dry-run registered a skill")
	}
	if _, err := os.Stat(filepath.Join(home, ".agents")); err == nil {
		t.Error("dry-run created the canonical layer")
	}
}

func TestHarvestReportsAlreadySymlinkedSkills(t *testing.T) {
	home := t.TempDir()
	canonical := filepath.Join(home, ".agents", "skills", "skill1")
	writeSkill(t, filepath.Join(canonical, "SKILL.md"), "skill1", "first")
	skillLink := filepath.Join(home, ".claude", "skills", "skill1")
	if err := os.MkdirAll(filepath.Dir(skillLink), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.FromSlash("../../.agents/skills/skill1"), skillLink); err != nil {
		t.Fatal(err)
	}
	service := NewService(&fakeManifest{}, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())

	report, err := service.Harvest(context.Background(), &fakeRegistrar{registered: map[string]governance.Skill{}}, HarvestRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var already *HarvestedSkill
	for i := range report.Centralized {
		if report.Centralized[i].FromAgent == agents.AgentClaude {
			already = &report.Centralized[i]
		}
	}
	if already == nil || already.Action != "already_symlinked" {
		t.Fatalf("the claude skill was not reported as already symlinked: %+v", report.Centralized)
	}
	if _, err := os.Lstat(skillLink); err != nil {
		t.Fatalf("the already symlinked skill was touched: %v", err)
	}
}

func TestHarvestSkipsBrokenSymlinks(t *testing.T) {
	home := t.TempDir()
	skillLink := filepath.Join(home, ".claude", "skills", "broken")
	if err := os.MkdirAll(filepath.Dir(skillLink), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/definitely/not/a/real/skill", skillLink); err != nil {
		t.Fatal(err)
	}
	service := NewService(&fakeManifest{}, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())

	report, err := service.Harvest(context.Background(), &fakeRegistrar{registered: map[string]governance.Skill{}}, HarvestRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Centralized) != 0 {
		t.Fatalf("the broken symlink was harvested: %+v", report.Centralized)
	}
	if len(report.Skipped) != 1 || report.Skipped[0].Skill != "broken" {
		t.Fatalf("the broken symlink was not skipped: %+v", report.Skipped)
	}
}

func TestHarvestReplacesPhysicalSkillDirectoryWithSymlink(t *testing.T) {
	home := t.TempDir()
	sourceDir := filepath.Join(home, ".claude", "skills", "physical")
	writeSkill(t, filepath.Join(sourceDir, "SKILL.md"), "physical", "first")
	service := NewService(&fakeManifest{}, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry())

	report, err := service.Harvest(context.Background(), &fakeRegistrar{registered: map[string]governance.Skill{}}, HarvestRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Centralized) != 1 || report.Centralized[0].Action != "symlinked" {
		t.Fatalf("report = %+v", report.Centralized)
	}
	if _, err := os.Lstat(sourceDir); err != nil {
		t.Fatalf("the physical skill directory was not replaced with a symlink: %v", err)
	}
	linkInfo, err := os.Lstat(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	if linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the source is not a symlink")
	}
}
