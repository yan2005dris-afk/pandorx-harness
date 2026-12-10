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

func TestSyncRefreshesManagedBuiltinAndReportsReferences(t *testing.T) {
	home := t.TempDir()
	id := "pandorx:delegate"
	old := []byte("---\nname: pandorx:delegate\ndescription: prior managed body\n---\n\n# Old\n")
	canonical := writeLegacyCanonical(t, home, id, old)
	agentIDs := []agents.AgentID{agents.AgentClaude, agents.AgentCodex, agents.AgentAntigravity}
	manifest := pandorxManifest(agentIDs, []string{id})
	manifest.Global.Canonical = []agents.CanonicalSkill{{
		ID: id, Path: canonical, Source: "builtin:" + id, Digest: digest(old), Created: true,
	}}
	fm := &fakeManifest{manifest: manifest}
	service := NewSyncService(fm, fakeCatalog{skills: []governance.Skill{builtinPandorxSkill(id)}}, fakeEnvironment{home: home}, agents.Registry())

	report, err := service.Sync(context.Background(), Request{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	want, _ := governance.BuiltinSkillBodyForMode(id, true)
	if got, err := os.ReadFile(canonical); err != nil || string(got) != string(want) {
		t.Fatalf("canonical = %q, err %v; want builtin body", got, err)
	}
	if len(report.Skills) != 1 || report.Skills[0].Status != "updated" || !contains(report.FilesWritten, canonical) {
		t.Fatalf("report = %+v, want updated canonical body in files_written", report)
	}
	wantMechanisms := map[agents.AgentID]string{
		agents.AgentClaude: agents.PublishedSymlink, agents.AgentCodex: agents.PublishedNative, agents.AgentAntigravity: agents.PublishedIndex,
	}
	if len(report.Skills[0].References) != len(wantMechanisms) {
		t.Fatalf("references = %+v, want all selected agents", report.Skills[0].References)
	}
	for _, reference := range report.Skills[0].References {
		if want := wantMechanisms[reference.Agent]; reference.Mechanism != want {
			t.Errorf("reference for %s uses %q, want %q", reference.Agent, reference.Mechanism, want)
		}
	}
	second, err := service.Sync(context.Background(), Request{})
	if err != nil || len(second.Skills) != 1 || second.Skills[0].Status != "unchanged" || contains(second.FilesWritten, canonical) {
		t.Errorf("second sync = %+v, err %v; want unchanged without canonical write", second, err)
	}
}

func TestSyncConflictPreservesExistingAgentReference(t *testing.T) {
	home := t.TempDir()
	id := "pandorx:delegate"
	canonical := filepath.Join(home, ".agents", "skills", canonicalSkillDirName(id), "SKILL.md")
	managed := []byte("---\nname: pandorx:delegate\ndescription: managed\n---\n\n# Managed\n")
	localEdit := []byte("---\nname: pandorx:delegate\ndescription: local edit\n---\n\n# Keep me\n")
	if err := os.MkdirAll(filepath.Dir(canonical), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(canonical, localEdit, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, ".claude", "skills", canonicalSkillDirName(id))
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(canonical), link); err != nil {
		t.Fatal(err)
	}
	agentID := agents.AgentClaude
	manifest := pandorxManifest([]agents.AgentID{agentID}, []string{id})
	manifest.Global.Canonical = []agents.CanonicalSkill{{ID: id, Path: canonical, Source: "builtin:" + id, Digest: digest(managed), Created: true}}
	manifest.Global.Published[agentID] = agents.PublishedAgent{Skills: []agents.PublishedSkill{{
		ID: id, Target: link, Kind: agents.PublishedSymlink, Source: canonical, Digest: digest(managed), Created: true,
	}}}
	fm := &fakeManifest{manifest: manifest}
	report, err := NewSyncService(fm, fakeCatalog{skills: []governance.Skill{builtinPandorxSkill(id)}}, fakeEnvironment{home: home}, agents.Registry()).Sync(context.Background(), Request{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(report.Skills) != 1 || report.Skills[0].Status != "conflict" || len(report.Skills[0].References) != 1 || report.Skills[0].References[0].Target != link {
		t.Fatalf("skill result = %+v, want conflict with prior reference", report.Skills)
	}
	if got, err := os.ReadFile(canonical); err != nil || string(got) != string(localEdit) {
		t.Errorf("local edit = %q, err %v; want preserved", got, err)
	}
	if got := fm.manifest.Global.Published[agentID].Skills; len(got) != 1 || got[0].Target != link {
		t.Errorf("published references = %+v, want previous link retained", got)
	}
}

func pandorxManifest(agentIDs []agents.AgentID, skillIDs []string) agents.Manifest {
	return testManifestWithPublished(agentIDs, agentIDs, nil, skillIDs)
}

func writeLegacyCanonical(t *testing.T, home, id string, content []byte) string {
	t.Helper()
	path := filepath.Join(home, ".agents", "skills", canonicalSkillDirName(id), "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func builtinPandorxSkill(id string) governance.Skill {
	for _, skill := range governance.BuiltinSkills() {
		if skill.ID == id {
			return skill
		}
	}
	return governance.Skill{}
}

func pandorxBackupPath(home, id string, content []byte) string {
	name := canonicalSkillDirName(id) + "-" + strings.TrimPrefix(digest(content), "sha256:") + ".bak"
	return filepath.Join(home, ".agents", "skills", ".pandorx-backups", name)
}

func pandorxSyncService(home string, manifest Manifest, skills []governance.Skill) *SyncService {
	return NewSyncService(manifest, fakeCatalog{skills: skills}, fakeEnvironment{home: home}, agents.Registry())
}
