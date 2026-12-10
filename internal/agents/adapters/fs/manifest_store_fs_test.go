package fs_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"github.com/yan2005dris-afk/pandorx/internal/agents/adapters/fs"
)

// TestTheManifestRecordsTheChoiceOfThePerson pins that the choice survives
// the closing of the setup: the agents the configuration goes into and the
// skills that go with them are written where the next run reads them.
func TestTheManifestRecordsTheChoiceOfThePerson(t *testing.T) {
	home := t.TempDir()
	m := &fs.ManifestStoreFS{HomeDir: home}

	targets := agents.ManifestTargets{
		Agents: []agents.AgentID{agents.AgentClaude, agents.AgentMCode},
		Roles:  []string{"implementer"},
		Skills: []string{"rtk"},
	}
	if err := m.SaveTargets(context.Background(), targets); err != nil {
		t.Fatalf("save the targets: %v", err)
	}

	manifest, exists, err := m.Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !exists {
		t.Fatal("the manifest does not exist after the write")
	}
	if manifest.Version != 2 {
		t.Errorf("the manifest is version %d, want 2", manifest.Version)
	}
	if len(manifest.Global.Targets.Agents) != 2 ||
		manifest.Global.Targets.Agents[0] != agents.AgentClaude ||
		manifest.Global.Targets.Agents[1] != agents.AgentMCode {
		t.Errorf("the agents recorded are %v, want the two the person chose", manifest.Global.Targets.Agents)
	}
	if len(manifest.Global.Targets.Skills) != 1 || manifest.Global.Targets.Skills[0] != "rtk" {
		t.Errorf("the skills recorded are %v, want [rtk]", manifest.Global.Targets.Skills)
	}
	if len(manifest.Global.Targets.Roles) != 1 || manifest.Global.Targets.Roles[0] != "implementer" {
		t.Errorf("the roles recorded are %v, want [implementer]", manifest.Global.Targets.Roles)
	}
}

// TestRecordingTheChoiceKeepsWhatWasPublished pins that the two things the
// manifest holds do not overwrite each other: the choice of the person and
// what pandorx published.
func TestRecordingTheChoiceKeepsWhatWasPublished(t *testing.T) {
	home := t.TempDir()
	m := &fs.ManifestStoreFS{HomeDir: home}

	manifest := agents.Manifest{
		Version: 2,
		Global: agents.ManifestScope{
			Published: map[agents.AgentID]agents.PublishedAgent{
				agents.AgentClaude: {Skills: []agents.PublishedSkill{{ID: "rtk", Target: "/home/user/.claude/skills/rtk", Kind: agents.PublishedSymlink}}},
			},
		},
	}
	if err := m.Write(context.Background(), manifest); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := m.SaveTargets(context.Background(), agents.ManifestTargets{Agents: []agents.AgentID{agents.AgentClaude}}); err != nil {
		t.Fatalf("save the targets: %v", err)
	}

	read, _, err := m.Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(read.Global.Published) != 1 {
		t.Errorf("the published records are %v, want the one that was there", read.Global.Published)
	}
	if len(read.Global.Targets.Agents) != 1 {
		t.Errorf("the targets are %v, want the one that was saved", read.Global.Targets.Agents)
	}
}

// TestTheFirstVersionOfTheManifestIsStillRead pins the compatibility: a
// machine that has the old manifest —a map of agent ids to a boolean— keeps
// saying which agents pandorx published to.
func TestTheFirstVersionOfTheManifestIsStillRead(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".pandorx", "agents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	payload := `{"agents":{"claude":true,"codex":false}}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(payload), 0o600); err != nil {
		t.Fatalf("write the manifest: %v", err)
	}

	m := &fs.ManifestStoreFS{HomeDir: home}
	managed, err := m.ManagedAgents(context.Background())
	if err != nil {
		t.Fatalf("managed agents: %v", err)
	}
	if !managed[agents.AgentClaude] {
		t.Errorf("the managed agents are %v, want claude", managed)
	}
	if managed[agents.AgentCodex] {
		t.Errorf("the managed agents are %v, want codex out", managed)
	}
}

// TestAMissingManifestIsNotAnError pins that a machine that never ran the
// setup has no manifest, and that is not a failure.
func TestAMissingManifestIsNotAnError(t *testing.T) {
	m := &fs.ManifestStoreFS{HomeDir: t.TempDir()}

	managed, err := m.ManagedAgents(context.Background())
	if err != nil {
		t.Fatalf("managed agents: %v", err)
	}
	if len(managed) != 0 {
		t.Errorf("the managed agents are %v, want none", managed)
	}

	manifest, exists, err := m.Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if exists {
		t.Errorf("the manifest exists: %+v", manifest)
	}
}

// TestAManifestThatCannotBeReadIsAnError pins that a broken manifest is not
// read as "nothing is managed": the failure has to travel, or a later apply
// could act on a home that pandorx already owns.
func TestAManifestThatCannotBeReadIsAnError(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".pandorx", "agents")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write the manifest: %v", err)
	}

	m := &fs.ManifestStoreFS{HomeDir: home}
	if _, err := m.ManagedAgents(context.Background()); err == nil {
		t.Error("a manifest that cannot be read was read as nothing managed")
	}
}
