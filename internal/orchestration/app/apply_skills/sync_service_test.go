package apply_skills

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// testManifestWithPublished builds a manifest where the given agents were
// previously published (installed) by pandorx, with the given skills as
// targets.
func testManifestWithPublished(published []agents.AgentID, targets []agents.AgentID, roles, skills []string) agents.Manifest {
	publishedMap := map[agents.AgentID]agents.PublishedAgent{}
	for _, id := range published {
		publishedMap[id] = agents.PublishedAgent{}
	}
	return agents.Manifest{
		Version: 2,
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents: targets,
				Roles:  roles,
				Skills: skills,
			},
			Published: publishedMap,
		},
	}
}

// TestTheSyncUpdatesOnlyInstalledAgents pins the core rule: sync re-applies
// only to agents that pandorx already published to, and leaves the rest
// alone.
func TestTheSyncUpdatesOnlyInstalledAgents(t *testing.T) {
	home := t.TempDir()
	workingDir := t.TempDir()
	t.Chdir(workingDir)
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	// Claude and Antigravity were previously published (installed).
	// Codex was never touched by pandorx.
	manifest := testManifestWithPublished(
		[]agents.AgentID{agents.AgentClaude, agents.AgentAntigravity},
		[]agents.AgentID{agents.AgentClaude, agents.AgentCodex, agents.AgentAntigravity},
		[]string{"implementer"},
		[]string{"rtk"},
	)
	antigravity := manifest.Global.Published[agents.AgentAntigravity]
	antigravity.Roles = []agents.PublishedRole{{
		ID: "implementer", Target: filepath.Join(t.TempDir(), ".agents", "agents", "implementer.md"),
		Digest: "previous-digest", Created: true,
	}}
	manifest.Global.Published[agents.AgentAntigravity] = antigravity
	store := &fakeManifest{manifest: manifest}
	service := NewSyncService(
		store,
		fakeCatalog{skills: []governance.Skill{{
			ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
		}}, roles: []governance.AgentProfile{{ID: "implementer"}}},
		fakeEnvironment{home: home, env: nil},
		agents.Registry(),
	)

	report, err := service.Sync(context.Background(), Request{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	roles := store.manifest.Global.Published[agents.AgentAntigravity].Roles
	if len(roles) != 1 || roles[0] != antigravity.Roles[0] {
		t.Errorf("Antigravity roles = %+v, want previous project role", roles)
	}
	if _, err := os.Stat(filepath.Join(workingDir, ".agents")); !os.IsNotExist(err) {
		t.Errorf("working directory .agents stat error = %v, want not exist", err)
	}
	if len(report.Skipped) != 1 || !strings.Contains(report.Skipped[0].Reason, "project root") {
		t.Errorf("skipped = %+v, want missing project root", report.Skipped)
	}

	// Only the two installed agents were updated.
	if len(report.AgentsUpdated) != 2 {
		t.Fatalf("sync updated %d agents, want 2 (claude and antigravity): %+v", len(report.AgentsUpdated), report.AgentsUpdated)
	}
	sort.Strings(report.AgentsUpdated)
	if report.AgentsUpdated[0] != string(agents.AgentAntigravity) || report.AgentsUpdated[1] != string(agents.AgentClaude) {
		t.Errorf("agents updated = %v, want [antigravity claude]", report.AgentsUpdated)
	}

	// Claude got its symlink again (idempotent, unchanged).
	link := filepath.Join(home, ".claude", "skills", "rtk")
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the link of Claude Code was not refreshed: %v", err)
	}

	// Antigravity got its index again.
	index := filepath.Join(home, ".gemini", "config", "skills.json")
	if _, err := os.Stat(index); err != nil {
		t.Errorf("the index of Antigravity was not refreshed: %v", err)
	}

	// Codex was never installed: nothing was written for it.
	if _, err := os.Stat(filepath.Join(home, ".codex")); err == nil {
		t.Error("codex was not installed but something was written under .codex")
	}
}

// TestTheSyncOmitsNeverInstalledAgents pins that agents without a Published
// entry are skipped intact.
func TestTheSyncOmitsNeverInstalledAgents(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	// No agent was ever published: nothing is installed.
	manifest := testManifestWithPublished(
		nil,
		[]agents.AgentID{agents.AgentClaude, agents.AgentCodex},
		nil,
		[]string{"rtk"},
	)
	service := NewSyncService(
		&fakeManifest{manifest: manifest},
		fakeCatalog{skills: []governance.Skill{{
			ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
		}}},
		fakeEnvironment{home: home, env: nil},
		agents.Registry(),
	)

	report, err := service.Sync(context.Background(), Request{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(report.AgentsUpdated) != 0 {
		t.Errorf("sync updated %d agents, want 0 (none installed): %+v", len(report.AgentsUpdated), report.AgentsUpdated)
	}
	if len(report.Skipped) != 0 {
		t.Errorf("sync skipped %d things, want none to skip: %+v", len(report.Skipped), report.Skipped)
	}

	// Nothing was written anywhere.
	if _, err := os.Stat(filepath.Join(home, ".agents")); err == nil {
		t.Error("sync wrote the canonical layer with no installed agents")
	}
}

// TestTheSyncIsIdempotent pins that running sync twice is the same as
// running it once: the second run changes nothing.
func TestTheSyncIsIdempotent(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifestWithPublished(
		[]agents.AgentID{agents.AgentClaude},
		[]agents.AgentID{agents.AgentClaude},
		nil,
		[]string{"rtk"},
	)
	service := NewSyncService(
		&fakeManifest{manifest: manifest},
		fakeCatalog{skills: []governance.Skill{{
			ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
		}}},
		fakeEnvironment{home: home, env: nil},
		agents.Registry(),
	)

	if _, err := service.Sync(context.Background(), Request{}); err != nil {
		t.Fatalf("the first sync: %v", err)
	}
	canonical := filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")
	first, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatalf("read the body: %v", err)
	}

	report, err := service.Sync(context.Background(), Request{})
	if err != nil {
		t.Fatalf("the second sync: %v", err)
	}
	if len(report.FilesWritten) != 0 {
		t.Errorf("the second sync wrote %d files again, want none (idempotent): %+v", len(report.FilesWritten), report.FilesWritten)
	}
	second, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatalf("read the body: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf("the body changed:\n%s\n%s", first, second)
	}
}

// TestTheSyncDryRunWritesNothing pins that dry-run reports without writing.
func TestTheSyncDryRunWritesNothing(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifestWithPublished(
		[]agents.AgentID{agents.AgentClaude},
		[]agents.AgentID{agents.AgentClaude},
		nil,
		[]string{"rtk"},
	)
	service := NewSyncService(
		&fakeManifest{manifest: manifest},
		fakeCatalog{skills: []governance.Skill{{
			ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
		}}},
		fakeEnvironment{home: home, env: nil},
		agents.Registry(),
	)

	report, err := service.Sync(context.Background(), Request{DryRun: true})
	if err != nil {
		t.Fatalf("sync dry-run: %v", err)
	}
	if !report.DryRun {
		t.Error("report.DryRun = false, want true")
	}
	if len(report.AgentsUpdated) != 1 {
		t.Errorf("dry-run reported %d agents updated, want 1: %+v", len(report.AgentsUpdated), report.AgentsUpdated)
	}

	// Nothing was actually written.
	if _, err := os.Stat(filepath.Join(home, ".agents")); err == nil {
		t.Error("dry-run wrote the canonical layer")
	}
}

// TestTheSyncPreservesSetupTargets pins that sync does not change which
// agents the person chose during setup: the manifest targets are restored
// after the sync writes.
func TestTheSyncPreservesSetupTargets(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	// Person chose claude and codex during setup, but only claude was
	// actually published (installed). Sync should not change targets to
	// only claude.
	originalTargets := []agents.AgentID{agents.AgentClaude, agents.AgentCodex}
	manifest := testManifestWithPublished(
		[]agents.AgentID{agents.AgentClaude},
		originalTargets,
		nil,
		[]string{"rtk"},
	)
	fm := &fakeManifest{manifest: manifest}
	service := NewSyncService(
		fm,
		fakeCatalog{skills: []governance.Skill{{
			ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
		}}},
		fakeEnvironment{home: home, env: nil},
		agents.Registry(),
	)

	if _, err := service.Sync(context.Background(), Request{}); err != nil {
		t.Fatalf("sync: %v", err)
	}

	stored := fm.manifest
	if len(stored.Global.Targets.Agents) != 2 {
		t.Fatalf("targets hold %d agents after sync, want 2 (setup choices preserved): %+v", len(stored.Global.Targets.Agents), stored.Global.Targets.Agents)
	}
	sort.Slice(stored.Global.Targets.Agents, func(i, j int) bool { return stored.Global.Targets.Agents[i] < stored.Global.Targets.Agents[j] })
	if stored.Global.Targets.Agents[0] != agents.AgentClaude || stored.Global.Targets.Agents[1] != agents.AgentCodex {
		t.Errorf("targets after sync = %v, want [claude codex]", stored.Global.Targets.Agents)
	}
}

// TestTheSyncPropagatesCatalogChanges pins acceptance criterion 2: when the
// catalog gains a skill, sync propagates it to installed agents in one step.
func TestTheSyncPropagatesCatalogChanges(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "impeccable", "SKILL.md")
	writeSkill(t, source, "impeccable", "the whole frontend design workflow")

	manifest := testManifestWithPublished(
		[]agents.AgentID{agents.AgentCodex},
		[]agents.AgentID{agents.AgentCodex},
		[]string{"implementer"},
		nil,
	)
	roles := []governance.AgentProfile{{
		ID:       "implementer",
		Version:  "1.0.0",
		SkillIDs: []string{"impeccable"},
	}}
	service := NewSyncService(
		&fakeManifest{manifest: manifest},
		fakeCatalog{
			skills: []governance.Skill{{
				ID: "impeccable", Version: "4.1.1", Source: "local:" + source, Path: source,
			}},
			roles: roles,
		},
		fakeEnvironment{home: home, env: nil},
		agents.Registry(),
	)

	report, err := service.Sync(context.Background(), Request{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(report.AgentsUpdated) != 1 || report.AgentsUpdated[0] != string(agents.AgentCodex) {
		t.Errorf("agents updated = %v, want [codex]", report.AgentsUpdated)
	}
	link := filepath.Join(home, ".agents", "skills", "impeccable", "SKILL.md")
	if _, err := os.Stat(link); err != nil {
		t.Errorf("the new skill was not propagated: %v", err)
	}
}

// TestTheSyncLeavesPersonOwnedFilesIntact pins that sync never overwrites
// a file the person owns, even on an installed agent.
func TestTheSyncLeavesPersonOwnedFilesIntact(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	// A person-owned file where Claude's link would go.
	owned := filepath.Join(home, ".claude", "skills", "rtk")
	if err := os.MkdirAll(filepath.Dir(owned), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(owned, []byte("mine\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	manifest := testManifestWithPublished(
		[]agents.AgentID{agents.AgentClaude},
		[]agents.AgentID{agents.AgentClaude},
		nil,
		[]string{"rtk"},
	)
	service := NewSyncService(
		&fakeManifest{manifest: manifest},
		fakeCatalog{skills: []governance.Skill{{
			ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
		}}},
		fakeEnvironment{home: home, env: nil},
		agents.Registry(),
	)

	report, err := service.Sync(context.Background(), Request{})
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(report.Skipped) != 1 {
		t.Fatalf("sync skipped %d things, want one (conflict): %+v", len(report.Skipped), report.Skipped)
	}
	if !strings.Contains(report.Skipped[0].Reason, "conflict") && !strings.Contains(report.Skipped[0].Reason, "already") {
		t.Errorf("skip reason = %q, want one about the conflict", report.Skipped[0].Reason)
	}

	content, err := os.ReadFile(owned)
	if err != nil {
		t.Fatalf("the person's file is gone: %v", err)
	}
	if string(content) != "mine\n" {
		t.Errorf("the person's file changed:\n%s", content)
	}
}

type callbackSyncManifest struct {
	*fakeManifest
	write func(agents.Manifest) error
}

func (m callbackSyncManifest) Write(ctx context.Context, manifest agents.Manifest) error {
	if m.write != nil {
		return m.write(manifest)
	}
	return m.fakeManifest.Write(ctx, manifest)
}

func prepareLegacyPandorxSkill(t *testing.T, home string) (string, []byte, string) {
	t.Helper()
	id := "pandorx:delegate"
	old := []byte("---\nname: pandorx:delegate\ndescription: legacy\n---\n\n# Legacy\n")
	return id, old, writeLegacyCanonical(t, home, id, old)
}

func TestSyncAdoptionGuards(t *testing.T) {
	for _, tc := range []struct {
		name, id, oldName, wantStatus                      string
		adopt, dryRun, notSelected, custom, local, symlink bool
	}{
		{name: "opt-in required", id: "pandorx:delegate", wantStatus: "conflict"},
		{name: "dry-run", id: "pandorx:delegate", adopt: true, dryRun: true, wantStatus: "adopted"},
		{name: "unselected", id: "pandorx:delegate", notSelected: true},
		{name: "unknown builtin", id: "pandorx:custom", adopt: true, custom: true, wantStatus: "conflict"},
		{name: "non-Pandorx", id: "personal-skill", adopt: true, custom: true, local: true, wantStatus: "conflict"},
		{name: "frontmatter mismatch", id: "pandorx:delegate", oldName: "personal-skill", adopt: true, wantStatus: "conflict"},
		{name: "canonical symlink", id: "pandorx:delegate", adopt: true, symlink: true, wantStatus: "conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, oldName := t.TempDir(), tc.oldName
			if oldName == "" {
				oldName = tc.id
			}
			old := []byte("---\nname: " + oldName + "\ndescription: legacy\n---\n\n# Legacy\n")
			canonical := writeLegacyCanonical(t, home, tc.id, old)
			if tc.symlink {
				outside := filepath.Join(home, "outside.md")
				if err := os.WriteFile(outside, old, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(canonical); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, canonical); err != nil {
					t.Fatal(err)
				}
			}
			skills := governance.BuiltinSkills()
			if tc.custom {
				source := filepath.Join(home, "source", "SKILL.md")
				writeSkill(t, source, tc.id, "current")
				sourceID := "builtin:" + tc.id
				if tc.local {
					sourceID = "local:" + source
				}
				skills = append(skills, governance.Skill{ID: tc.id, Source: sourceID, Path: source})
			}
			selected := []string{tc.id}
			if tc.notSelected {
				selected = []string{"pandorx:status"}
			}
			fm := &fakeManifest{manifest: pandorxManifest([]agents.AgentID{agents.AgentClaude}, selected)}
			report, err := pandorxSyncService(home, fm, skills).Sync(context.Background(), Request{DryRun: tc.dryRun, AdoptPandorxSkills: tc.adopt})
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			status := ""
			for _, result := range report.Skills {
				if result.ID == tc.id {
					status = result.Status
				}
			}
			if status != tc.wantStatus {
				t.Fatalf("status for %s = %q, want %q; report %+v", tc.id, status, tc.wantStatus, report.Skills)
			}
			if got, err := os.ReadFile(canonical); err != nil || string(got) != string(old) {
				t.Errorf("canonical = %q, err %v; want original", got, err)
			}
			if _, err := os.Lstat(pandorxBackupPath(home, tc.id, old)); !os.IsNotExist(err) {
				t.Errorf("backup Lstat error = %v, want no backup", err)
			}
			if tc.symlink {
				info, err := os.Lstat(canonical)
				if err != nil {
					t.Errorf("Lstat canonical symlink: %v", err)
				} else if info.Mode()&os.ModeSymlink == 0 {
					t.Error("canonical symlink was replaced")
				}
			}
		})
	}
}

func TestSyncAdoptsBuiltinPandorxSkillSafely(t *testing.T) {
	home := t.TempDir()
	id, old, canonical := prepareLegacyPandorxSkill(t, home)
	backupDir := filepath.Join(home, ".agents", "skills", ".pandorx-backups")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(backupDir, 0o755); err != nil {
		t.Fatal(err)
	}
	backup := pandorxBackupPath(home, id, old)
	linkedFile := filepath.Join(home, "linked-backup-source")
	if err := os.WriteFile(linkedFile, old, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(linkedFile, backup); err != nil {
		if err := os.WriteFile(backup, old, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	agentIDs := []agents.AgentID{agents.AgentClaude, agents.AgentCodex, agents.AgentAntigravity}
	fm := &fakeManifest{manifest: pandorxManifest(agentIDs, []string{id})}
	service := pandorxSyncService(home, fm, []governance.Skill{builtinPandorxSkill(id)})

	report, err := service.Sync(context.Background(), Request{AdoptPandorxSkills: true})
	if err != nil {
		t.Fatalf("adopt sync: %v", err)
	}
	want, _ := governance.BuiltinSkillBodyForMode(id, true)
	if got, err := os.ReadFile(canonical); err != nil || string(got) != string(want) {
		t.Fatalf("canonical body = %q, err %v", got, err)
	}
	if len(fm.manifest.Global.Canonical) != 1 {
		t.Fatalf("canonical records = %+v", fm.manifest.Global.Canonical)
	}
	record := fm.manifest.Global.Canonical[0]
	if record.BackupPath != backup || record.BackupDigest != digest(old) || record.Digest != digest(want) {
		t.Fatalf("canonical record = %+v", record)
	}
	if got, err := os.ReadFile(backup); err != nil || string(got) != string(old) || digest(got) != record.BackupDigest {
		t.Fatalf("backup = %q, err %v", got, err)
	}
	if len(report.Skills) != 1 || report.Skills[0].Status != "adopted" || report.Skills[0].CanonicalPath != canonical || report.Skills[0].BackupPath != backup {
		t.Fatalf("skill results = %+v", report.Skills)
	}
	backupInfo, err := os.Stat(backup)
	if err != nil || backupInfo.Mode().Perm() != 0o600 {
		t.Errorf("backup permissions = %v, err %v", backupInfo, err)
	}
	if info, err := os.Stat(backupDir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("backup directory permissions = %v, err %v", info, err)
	}
	if info, err := os.Stat(linkedFile); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("hard-link source permissions = %v, err %v", info, err)
	}
	if !contains(report.FilesWritten, backup) {
		t.Errorf("files_written = %v, want backup %s", report.FilesWritten, backup)
	}
	second, err := service.Sync(context.Background(), Request{})
	if err != nil {
		t.Fatalf("idempotent sync: %v", err)
	}
	if len(second.FilesWritten) != 0 || len(second.Skills) != 1 || second.Skills[0].Status != "unchanged" {
		t.Errorf("second sync = %+v, want unchanged and no writes", second)
	}

	apply := NewService(fm, fakeCatalog{skills: []governance.Skill{builtinPandorxSkill(id)}}, fakeEnvironment{home: home}, agents.Registry())
	if _, err := apply.Revert(context.Background(), Request{}); err != nil {
		t.Fatalf("revert adopted skill: %v", err)
	}
	if got, err := os.ReadFile(canonical); err != nil || string(got) != string(old) {
		t.Errorf("reverted canonical = %q, err %v", got, err)
	}
	if len(fm.manifest.Global.Canonical) != 0 {
		t.Errorf("canonical manifest after revert = %+v, want no managed body", fm.manifest.Global.Canonical)
	}
}

func TestSyncAdoptionRollsBackOnWriteFailuresAndReportsRollbackErrors(t *testing.T) {
	for _, tc := range []struct {
		name         string
		prepare      func(*testing.T, string, string, *fakeManifest) Manifest
		rollbackFail bool
	}{
		{name: "backup", prepare: func(t *testing.T, home, canonical string, fm *fakeManifest) Manifest {
			old := []byte("---\nname: pandorx:delegate\ndescription: legacy\n---\n\n# Legacy\n")
			backup := pandorxBackupPath(home, "pandorx:delegate", old)
			if err := os.MkdirAll(backup, 0o700); err != nil {
				t.Fatal(err)
			}
			return fm
		}},
		{name: "publication", prepare: func(t *testing.T, home, canonical string, fm *fakeManifest) Manifest {
			if err := os.WriteFile(filepath.Join(home, ".claude"), []byte("block"), 0o600); err != nil {
				t.Fatal(err)
			}
			return fm
		}},
		{name: "manifest", prepare: func(_ *testing.T, _, _ string, fm *fakeManifest) Manifest {
			return callbackSyncManifest{fakeManifest: fm, write: func(agents.Manifest) error { return errors.New("manifest rejected") }}
		}},
		{name: "rollback", prepare: func(_ *testing.T, _, canonical string, fm *fakeManifest) Manifest {
			return callbackSyncManifest{fakeManifest: fm, write: func(agents.Manifest) error {
				if err := os.Remove(canonical); err != nil {
					return err
				}
				if err := os.Mkdir(canonical, 0o700); err != nil {
					return err
				}
				return errors.New("manifest rejected")
			}}
		}, rollbackFail: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			id, old, canonical := prepareLegacyPandorxSkill(t, home)
			base := &fakeManifest{manifest: pandorxManifest([]agents.AgentID{agents.AgentClaude}, []string{id})}
			manifest := tc.prepare(t, home, canonical, base)
			service := pandorxSyncService(home, manifest, []governance.Skill{builtinPandorxSkill(id)})
			_, err := service.Sync(context.Background(), Request{AdoptPandorxSkills: true})
			if err == nil {
				t.Fatal("sync succeeded, want injected write failure")
			}
			if tc.rollbackFail && (!strings.Contains(err.Error(), "rollback") || !strings.Contains(err.Error(), "manifest rejected")) {
				t.Errorf("error = %q, want manifest and rollback failures", err)
			}
			if !tc.rollbackFail {
				got, readErr := os.ReadFile(canonical)
				if readErr != nil || string(got) != string(old) {
					t.Errorf("canonical = %q, err %v; want original", got, readErr)
				}
			}
			backup := pandorxBackupPath(home, id, old)
			gotBackup, backupErr := os.ReadFile(backup)
			if tc.rollbackFail {
				if backupErr != nil || string(gotBackup) != string(old) {
					t.Errorf("preserved backup = %q, err %v; want legacy bytes", gotBackup, backupErr)
				}
			} else if backupErr == nil {
				t.Error("failed sync left a backup without its manifest record")
			}
		})
	}
}

func TestRevertAdoptedSkillPreservesUnrecoverableState(t *testing.T) {
	for _, tc := range []struct {
		name, reason string
		edit         bool
	}{
		{name: "missing backup", reason: "backup"},
		{name: "later user edit", reason: "changed outside", edit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			id, old, canonical := prepareLegacyPandorxSkill(t, home)
			fm := &fakeManifest{manifest: pandorxManifest([]agents.AgentID{agents.AgentClaude}, []string{id})}
			service := pandorxSyncService(home, fm, []governance.Skill{builtinPandorxSkill(id)})
			if _, err := service.Sync(context.Background(), Request{AdoptPandorxSkills: true}); err != nil {
				t.Fatal(err)
			}
			managed, err := os.ReadFile(canonical)
			if err != nil {
				t.Fatal(err)
			}
			backup := pandorxBackupPath(home, id, old)
			want := managed
			if tc.edit {
				want = []byte("---\nname: pandorx:delegate\ndescription: local edit\n---\n\n# Keep me\n")
				if err := os.WriteFile(canonical, want, 0o600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Remove(backup); err != nil {
				t.Fatal(err)
			}
			report, err := NewService(fm, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry()).Revert(context.Background(), Request{})
			if err != nil || len(report.Skipped) == 0 || !strings.Contains(report.Skipped[0].Reason, tc.reason) {
				t.Fatalf("revert = %+v, err %v; want preserved conflict", report, err)
			}
			if got, err := os.ReadFile(canonical); err != nil || string(got) != string(want) {
				t.Errorf("canonical = %q, err %v; want unchanged", got, err)
			}
			if tc.edit {
				if got, err := os.ReadFile(backup); err != nil || string(got) != string(old) {
					t.Errorf("backup = %q, err %v; want preserved", got, err)
				}
			}
			if len(fm.manifest.Global.Canonical) != 1 {
				t.Errorf("manifest lost recovery record: %+v", fm.manifest.Global.Canonical)
			}
		})
	}
}

func TestRevertRejectsAdoptedCanonicalPathOutsideLayer(t *testing.T) {
	home := t.TempDir()
	id := "pandorx:delegate"
	old := []byte("---\nname: pandorx:delegate\ndescription: legacy\n---\n\n# Legacy\n")
	managed, _ := governance.BuiltinSkillBodyForMode(id, true)
	outside := filepath.Join(home, "outside.md")
	if err := os.WriteFile(outside, managed, 0o600); err != nil {
		t.Fatal(err)
	}
	backup := pandorxBackupPath(home, id, old)
	if err := os.MkdirAll(filepath.Dir(backup), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backup, old, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := pandorxManifest(nil, nil)
	manifest.Global.Canonical = []agents.CanonicalSkill{{
		ID: id, Path: outside, Digest: digest(managed), BackupPath: backup, BackupDigest: digest(old),
	}}
	fm := &fakeManifest{manifest: manifest}
	report, err := NewService(fm, fakeCatalog{}, fakeEnvironment{home: home}, agents.Registry()).Revert(context.Background(), Request{})
	if err != nil {
		t.Fatalf("revert: %v", err)
	}
	if len(report.Skipped) == 0 {
		t.Fatal("revert accepted a canonical path outside the shared layer")
	}
	if got, err := os.ReadFile(outside); err != nil || string(got) != string(managed) {
		t.Errorf("outside file = %q, err %v; want unchanged", got, err)
	}
}
