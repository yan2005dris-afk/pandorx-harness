package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/agents"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
)

// fakeManifest is the manifest of a machine, in memory.
type fakeManifest struct {
	manifest agents.Manifest
	writes   int
}

func (m *fakeManifest) Read(context.Context) (agents.Manifest, bool, error) {
	return m.manifest, true, nil
}

func (m *fakeManifest) Write(_ context.Context, manifest agents.Manifest) error {
	m.manifest = manifest
	m.writes++
	return nil
}

// fakeCatalog is the catalog of a machine, in memory.
type fakeCatalog struct {
	skills  []capabilities.Skill
	roles   []capabilities.AgentProfile
	servers []capabilities.MCPServer
}

func (c fakeCatalog) ListSkills(context.Context) ([]capabilities.Skill, error) {
	return c.skills, nil
}

func (c fakeCatalog) ListAgentProfiles(context.Context) ([]capabilities.AgentProfile, error) {
	return c.roles, nil
}

func (c fakeCatalog) ListMCPServers(context.Context) ([]capabilities.MCPServer, error) {
	return c.servers, nil
}

// fakeEnvironment is the home of a machine and the environment it has.
type fakeEnvironment struct {
	home string
	env  map[string]string
}

func (e fakeEnvironment) HomeDir() (string, error) { return e.home, nil }

func (e fakeEnvironment) Env(name string) string { return e.env[name] }

// writeSkill writes the body of a skill on the disk.
func writeSkill(t *testing.T, path, name, description string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	content := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# %s\n", name, description, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// newTestService builds an apply over a temporary home and the real
// registry of the agents.
//
// The registry is the real one on purpose: the destinations of the apply
// are checked against it, and a test over a registry of its own would
// prove nothing about the machine.
func newTestService(t *testing.T, home string, env map[string]string, manifest agents.Manifest, skills []capabilities.Skill, roles []capabilities.AgentProfile) *Service {
	t.Helper()
	return NewService(
		&fakeManifest{manifest: manifest},
		fakeCatalog{skills: skills, roles: roles},
		fakeEnvironment{home: home, env: env},
		agents.Registry(),
	)
}

// testManifest is the manifest of a machine where the person chose these
// agents and these skills.
func testManifest(ids []agents.AgentID, roles, skills []string) agents.Manifest {
	return agents.Manifest{
		Version: 2,
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents: ids,
				Roles:  roles,
				Skills: skills,
			},
		},
	}
}

// TestTheApplyPublishesTheBodyAndTheReferenceOfEveryAgent pins the whole
// model: one canonical body, and the reference each agent supports.
func TestTheApplyPublishesTheBodyAndTheReferenceOfEveryAgent(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentCodex, agents.AgentAntigravity, agents.AgentMCode},
		nil,
		[]string{"rtk"},
	)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Skipped) != 0 {
		t.Fatalf("the apply skipped something: %+v", report.Skipped)
	}
	if len(report.Published) != 4 {
		t.Fatalf("the apply published %d skills, want one for each of the four agents: %+v", len(report.Published), report.Published)
	}

	// The canonical body.
	canonical := filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")
	body, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatalf("the canonical body was not written: %v", err)
	}
	if !strings.Contains(string(body), "name: rtk") {
		t.Errorf("the canonical body has no frontmatter:\n%s", body)
	}

	// Claude Code gets a relative link to the canonical directory.
	link := filepath.Join(home, ".claude", "skills", "rtk")
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("the link of Claude Code was not written: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the path of Claude Code is not a link")
	}
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("read the link: %v", err)
	}
	if filepath.IsAbs(target) {
		t.Errorf("the link is absolute (%q) and it does not survive a move of the home", target)
	}
	resolved, err := filepath.EvalSymlinks(link)
	if err != nil {
		t.Fatalf("the link does not resolve: %v", err)
	}
	if want := filepath.Join(home, ".agents", "skills", "rtk"); resolved != want {
		t.Errorf("the link points at %q, want %q", resolved, want)
	}

	// Antigravity gets an entry in its index.
	raw, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "skills.json"))
	if err != nil {
		t.Fatalf("the index of Antigravity was not written: %v", err)
	}
	var index struct {
		Entries []struct {
			Path        string   `json:"path"`
			IncludeOnly []string `json:"include_only"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatalf("the index does not parse: %v", err)
	}
	if len(index.Entries) != 1 {
		t.Fatalf("the index holds %d entries, want one: %s", len(index.Entries), raw)
	}
	if index.Entries[0].Path != filepath.Join(home, ".agents", "skills") {
		t.Errorf("the entry points at %q, want the canonical layer", index.Entries[0].Path)
	}
	if len(index.Entries[0].IncludeOnly) != 1 || index.Entries[0].IncludeOnly[0] != "rtk" {
		t.Errorf("the entry names %v, want [rtk]", index.Entries[0].IncludeOnly)
	}

	// The manifest says what was written.
	stored := service.manifest.(*fakeManifest).manifest
	if len(stored.Global.Canonical) != 1 {
		t.Fatalf("the manifest holds %d canonical bodies, want one", len(stored.Global.Canonical))
	}
	if stored.Global.Canonical[0].Path != canonical {
		t.Errorf("the manifest says the body is at %q, want %q", stored.Global.Canonical[0].Path, canonical)
	}
	for _, id := range []agents.AgentID{agents.AgentClaude, agents.AgentCodex, agents.AgentAntigravity, agents.AgentMCode} {
		record, ok := stored.Global.Published[id]
		if !ok {
			t.Fatalf("the manifest says nothing about %s", id)
		}
		if len(record.Skills) != 1 || record.Skills[0].ID != "rtk" {
			t.Errorf("the manifest says %s has %+v, want the skill rtk", id, record.Skills)
		}
	}
}

// TestTheApplyIsIdempotent pins that applying twice is the same as
// applying once: the second run changes nothing.
func TestTheApplyIsIdempotent(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentAntigravity},
		nil,
		[]string{"rtk"},
	)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("the first apply: %v", err)
	}
	canonical := filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")
	first, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatalf("read the body: %v", err)
	}

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("the second apply: %v", err)
	}
	for _, publication := range report.Published {
		if publication.Action == ActionWritten {
			t.Errorf("the second apply wrote %s again: %+v", publication.Skill, publication)
		}
	}
	second, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatalf("read the body: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf("the body changed:\n%s\n%s", first, second)
	}
}

// TestTheApplyLeavesWhatItDoesNotOwn pins the rule that decides the whole
// slice: a path that exists and is not pandorx's is reported and left
// alone.
func TestTheApplyLeavesWhatItDoesNotOwn(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	// A file of the person where the link of Claude Code would go.
	owned := filepath.Join(home, ".claude", "skills", "rtk")
	if err := os.MkdirAll(filepath.Dir(owned), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(owned, []byte("mine\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	manifest := testManifest([]agents.AgentID{agents.AgentClaude}, nil, []string{"rtk"})
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Skipped) != 1 {
		t.Fatalf("the apply skipped %d things, want one: %+v", len(report.Skipped), report.Skipped)
	}
	if report.Skipped[0].Agent != agents.AgentClaude {
		t.Errorf("the skip names the agent %q, want claude", report.Skipped[0].Agent)
	}

	content, err := os.ReadFile(owned)
	if err != nil {
		t.Fatalf("the file of the person is gone: %v", err)
	}
	if string(content) != "mine\n" {
		t.Errorf("the file of the person changed:\n%s", content)
	}
}

// TestTheApplyReportsASkillWithoutABody pins that a skill the person did
// not install is reported and not published.
func TestTheApplyReportsASkillWithoutABody(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest([]agents.AgentID{agents.AgentCodex}, nil, []string{"impeccable"})
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "impeccable", Version: "4.1.1", Source: "npm:impeccable",
	}}, nil)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Skipped) != 1 {
		t.Fatalf("the apply skipped %d things, want one: %+v", len(report.Skipped), report.Skipped)
	}
	if !strings.Contains(report.Skipped[0].Reason, "no body") {
		t.Errorf("the reason is %q, want one that says the skill has no body", report.Skipped[0].Reason)
	}
	if len(report.Published) != 0 {
		t.Errorf("the apply published something without a body: %+v", report.Published)
	}
}

// TestTheApplyDoesNothingWithoutAnAgent pins that an apply with no agent
// chosen says so instead of writing anything.
func TestTheApplyDoesNothingWithoutAnAgent(t *testing.T) {
	home := t.TempDir()
	manifest := testManifest(nil, nil, []string{"rtk"})
	service := newTestService(t, home, nil, manifest, nil, nil)

	if _, err := service.Apply(context.Background(), Request{}); err != ErrNoAgentChosen {
		t.Fatalf("the apply returned %v, want %v", err, ErrNoAgentChosen)
	}
	if _, err := os.Stat(filepath.Join(home, ".agents")); err == nil {
		t.Error("the apply wrote the canonical layer without an agent")
	}
}

// TestTheApplyFollowsTheRelocatedRootOfAnAgent pins that a machine that
// moves the root of an agent gets the reference in the moved place.
func TestTheApplyFollowsTheRelocatedRootOfAnAgent(t *testing.T) {
	home := t.TempDir()
	moved := filepath.Join(home, "elsewhere", "claude")
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifest([]agents.AgentID{agents.AgentClaude}, nil, []string{"rtk"})
	service := newTestService(t, home, map[string]string{"CLAUDE_CONFIG_DIR": moved}, manifest, []capabilities.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	link := filepath.Join(moved, "skills", "rtk")
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("the link was not written in the moved root: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "rtk")); err == nil {
		t.Error("the link was written in the root the agent does not read")
	}
}

// TestTheRevertRemovesOnlyWhatPandorxPublished pins the reverse: the
// revert undoes the publication and nothing else.
func TestTheRevertRemovesOnlyWhatPandorxPublished(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentCodex},
		nil,
		[]string{"rtk"},
	)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	if _, err := service.Revert(context.Background(), Request{}); err != nil {
		t.Fatalf("revert: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "rtk")); err == nil {
		t.Error("the link of Claude Code is still there")
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")); err == nil {
		t.Error("the canonical body is still there")
	}
	if _, err := os.Stat(source); err != nil {
		t.Errorf("the body of the person was removed: %v", err)
	}

	stored := service.manifest.(*fakeManifest).manifest
	if len(stored.Global.Published) != 0 {
		t.Errorf("the manifest still says %+v was published", stored.Global.Published)
	}
	if len(stored.Global.Canonical) != 0 {
		t.Errorf("the manifest still says %+v was published", stored.Global.Canonical)
	}
}

// TestTheRevertLeavesABodyThatWasAlreadyThere pins that the shared layer
// survives the revert: a body the person had before is theirs.
func TestTheRevertLeavesABodyThatWasAlreadyThere(t *testing.T) {
	home := t.TempDir()
	canonical := filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")
	writeSkill(t, canonical, "rtk", "the proxy that cuts the output")

	manifest := testManifest([]agents.AgentID{agents.AgentCodex}, nil, []string{"rtk"})
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + canonical, Path: canonical,
	}}, nil)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Published) != 1 || report.Published[0].Action != ActionAdopted {
		t.Fatalf("the apply published %+v, want one adopted body", report.Published)
	}
	if _, err := service.Revert(context.Background(), Request{}); err != nil {
		t.Fatalf("revert: %v", err)
	}
	if _, err := os.Stat(canonical); err != nil {
		t.Errorf("the body of the person was removed: %v", err)
	}
}

// TestTheApplyNeverWritesALocationOfKindState pins the safety rule of the
// slice: nothing that pandorx writes is inside a location that holds the
// credentials of an agent.
func TestTheApplyNeverWritesALocationOfKindState(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentCodex, agents.AgentAntigravity, agents.AgentMCode},
		nil,
		[]string{"rtk"},
	)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	for _, descriptor := range agents.Registry() {
		for _, location := range descriptor.Locations {
			if location.Kind != agents.LocationState {
				continue
			}
			resolved := strings.Replace(location.Path, "~", home, 1)
			for _, publication := range service.manifest.(*fakeManifest).manifest.Global.Published {
				for _, skill := range publication.Skills {
					if strings.HasPrefix(skill.Target, resolved) {
						t.Errorf("%s was written inside %s, a location of kind state", skill.Target, resolved)
					}
				}
			}
			for _, canonical := range service.manifest.(*fakeManifest).manifest.Global.Canonical {
				if strings.HasPrefix(canonical.Path, resolved) {
					t.Errorf("%s was written inside %s, a location of kind state", canonical.Path, resolved)
				}
			}
		}
	}
}

// TestTheApplyUndoesWhatItWroteWhenItFails pins the rollback: a write that
// fails stops the apply and leaves the machine as it was.
func TestTheApplyUndoesWhatItWroteWhenItFails(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	// A directory where the index of Antigravity goes: the write of the
	// index cannot succeed.
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "config", "skills.json"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentAntigravity},
		nil,
		[]string{"rtk"},
	)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	if _, err := service.Apply(context.Background(), Request{}); err == nil {
		t.Fatal("the apply succeeded and the write of the index could not")
	}
	if _, err := os.Lstat(filepath.Join(home, ".claude", "skills", "rtk")); err == nil {
		t.Error("the link of Claude Code is still there")
	}
	if _, err := os.Stat(filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")); err == nil {
		t.Error("the canonical body is still there")
	}
}

// TestTheApplyPublishesWhatTheRolesBring pins the union: the skills of the
// chosen roles are published even when the person did not mark them one by
// one.
func TestTheApplyPublishesWhatTheRolesBring(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "impeccable", "SKILL.md")
	writeSkill(t, source, "impeccable", "the whole frontend design workflow")

	roles := []capabilities.AgentProfile{{
		ID: "implementer", Version: "1.0.0", SkillIDs: []string{"impeccable"},
	}}
	manifest := testManifest([]agents.AgentID{agents.AgentCodex}, []string{"implementer"}, nil)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "impeccable", Version: "4.1.1", Source: "local:" + source, Path: source,
	}}, roles)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Published) != 1 || report.Published[0].Skill != "impeccable" {
		t.Fatalf("the apply published %+v, want the skill the role brings", report.Published)
	}
}

// TestTheApplyMergesMultipleSkillsIntoOneAntigravityIndexEntry reproduces the
// conflict bug: two skills published to Antigravity share one index entry per
// canonical layer, so the second skill must be merged into include_only of
// the existing entry instead of being rejected as a conflict.
func TestTheApplyMergesMultipleSkillsIntoOneAntigravityIndexEntry(t *testing.T) {
	home := t.TempDir()

	sourceRtk := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, sourceRtk, "rtk", "the proxy that cuts the output")

	sourceOther := filepath.Join(home, "src", "other", "SKILL.md")
	writeSkill(t, sourceOther, "other-skill", "another skill")

	manifest := testManifest(
		[]agents.AgentID{agents.AgentAntigravity},
		nil,
		[]string{"rtk", "other-skill"},
	)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{
		{ID: "rtk", Version: "1.0", Source: "local:" + sourceRtk, Path: sourceRtk},
		{ID: "other-skill", Version: "1.0", Source: "local:" + sourceOther, Path: sourceOther},
	}, nil)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Skipped) != 0 {
		t.Fatalf("the apply skipped something: %+v", report.Skipped)
	}
	if len(report.Published) != 2 {
		t.Fatalf("the apply published %d skills, want two for antigravity: %+v", len(report.Published), report.Published)
	}

	// The index of Antigravity must hold a single entry naming both skills.
	raw, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "skills.json"))
	if err != nil {
		t.Fatalf("the index of Antigravity was not written: %v", err)
	}
	var index struct {
		Entries []struct {
			Path        string   `json:"path"`
			IncludeOnly []string `json:"include_only"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatalf("the index does not parse: %v", err)
	}
	if len(index.Entries) != 1 {
		t.Fatalf("the index holds %d entries, want one: %s", len(index.Entries), raw)
	}
	if index.Entries[0].Path != filepath.Join(home, ".agents", "skills") {
		t.Errorf("the entry points at %q, want the canonical layer", index.Entries[0].Path)
	}
	got := index.Entries[0].IncludeOnly
	sort.Strings(got)
	want := []string{"other-skill", "rtk"}
	if len(got) != len(want) {
		t.Fatalf("the entry names %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("the entry names %v, want %v", got, want)
		}
	}
}

func TestSkillsToPublish(t *testing.T) {
	t.Run("unions the skills of every targeted agent", func(t *testing.T) {
		targets := agents.ManifestTargets{
			Agents: []agents.AgentID{agents.AgentClaude, agents.AgentCodex},
			AgentSkills: map[agents.AgentID][]string{
				agents.AgentClaude: {"skill1"},
				agents.AgentCodex:  {"skill2"},
			},
			Roles:  []string{},
			Skills: []string{"skill0"},
		}
		roles := []capabilities.AgentProfile{}
		skills := skillsToPublish(targets, roles)
		want := []string{"skill0", "skill1", "skill2"}
		if len(skills) != len(want) {
			t.Fatalf("skillsToPublish = %v, want %v", skills, want)
		}
		for i := range want {
			if skills[i] != want[i] {
				t.Fatalf("skillsToPublish = %v, want %v", skills, want)
			}
		}
	})

	t.Run("deduplicates the skills of an agent", func(t *testing.T) {
		targets := agents.ManifestTargets{
			Agents: []agents.AgentID{agents.AgentClaude},
			AgentSkills: map[agents.AgentID][]string{
				agents.AgentClaude: {"skill1", "skill1", "skill2"},
			},
			Roles:  []string{},
			Skills: []string{},
		}
		roles := []capabilities.AgentProfile{}
		skills := skillsToPublish(targets, roles)
		count := 0
		for _, s := range skills {
			if s == "skill1" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("expected skill1 to appear exactly once, got %d", count)
		}
	})
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}

func TestApplyPublishesOnlyTheAssignedAgentSkills(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "skill1", "SKILL.md")
	writeSkill(t, source, "skill1", "first")
	manifest := agents.Manifest{
		Version: 2,
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents: []agents.AgentID{agents.AgentClaude, agents.AgentCodex},
				AgentSkills: map[agents.AgentID][]string{
					agents.AgentClaude: {"skill1"},
				},
			},
		},
	}
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "skill1", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Published) != 1 {
		t.Fatalf("the apply published %d skills, want one for claude only: %+v", len(report.Published), report.Published)
	}
	if report.Published[0].Agent != agents.AgentClaude || report.Published[0].Skill != "skill1" {
		t.Fatalf("the publication is %+v, want claude/skill1", report.Published[0])
	}
}

func TestApplyUnassignRemovesOnlyTheAgentSymlink(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "skill1", "SKILL.md")
	writeSkill(t, source, "skill1", "first")
	claudeLink := filepath.Join(home, ".claude", "skills", "skill1")
	opencodeLink := filepath.Join(home, ".config", "opencode", "skills", "skill1")
	manifest := agents.Manifest{
		Version: 2,
		Global: agents.ManifestScope{
			Targets: agents.ManifestTargets{
				Agents: []agents.AgentID{agents.AgentClaude, agents.AgentOpenCode},
				AgentSkills: map[agents.AgentID][]string{
					agents.AgentClaude:   {},
					agents.AgentOpenCode: {"skill1"},
				},
			},
			Published: map[agents.AgentID]agents.PublishedAgent{
				agents.AgentClaude: {
					Skills: []agents.PublishedSkill{{
						ID: "skill1", Kind: agents.PublishedSymlink, Target: claudeLink, Created: true,
					}},
				},
				agents.AgentOpenCode: {
					Skills: []agents.PublishedSkill{{
						ID: "skill1", Kind: agents.PublishedSymlink, Target: opencodeLink, Created: true,
					}},
				},
			},
		},
	}
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "skill1", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Removed) != 1 {
		t.Fatalf("the apply removed %d skills, want one for claude only: %+v", len(report.Removed), report.Removed)
	}
	if report.Removed[0].Agent != agents.AgentClaude || report.Removed[0].Skill != "skill1" {
		t.Fatalf("the removal is %+v, want claude/skill1", report.Removed[0])
	}
	if _, err := os.Lstat(claudeLink); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the claude link was not removed: %v", err)
	}
	if _, err := os.Lstat(opencodeLink); err != nil {
		t.Fatalf("the opencode link was removed: %v", err)
	}
}

func TestApplyPublishesCommonRoleSkillsToEveryAgent(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "impeccable", "SKILL.md")
	writeSkill(t, source, "impeccable", "the whole frontend design workflow")
	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentCodex},
		[]string{"implementer"},
		nil,
	)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{{
		ID: "impeccable", Version: "4.1.1", Source: "local:" + source, Path: source,
	}}, []capabilities.AgentProfile{{
		ID: "implementer", Version: "1.0.0", SkillIDs: []string{"impeccable"},
	}})

	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(report.Published) != 2 {
		t.Fatalf("the apply published %d skills, want one for each agent: %+v", len(report.Published), report.Published)
	}
	if report.Published[0].Agent != agents.AgentClaude || report.Published[0].Skill != "impeccable" {
		t.Fatalf("the first publication is %+v, want claude/impeccable", report.Published[0])
	}
	if report.Published[1].Agent != agents.AgentCodex || report.Published[1].Skill != "impeccable" {
		t.Fatalf("the second publication is %+v, want codex/impeccable", report.Published[1])
	}
}

func TestReconcileIndexIncludeOnly(t *testing.T) {
	home := t.TempDir()
	sourceRtk := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, sourceRtk, "rtk", "the proxy that cuts the output")
	sourceOther := filepath.Join(home, "src", "other", "SKILL.md")
	writeSkill(t, sourceOther, "other-skill", "another skill")
	manifest := testManifest([]agents.AgentID{agents.AgentAntigravity}, nil, nil)
	service := newTestService(t, home, nil, manifest, []capabilities.Skill{
		{ID: "rtk", Version: "1.0", Source: "local:" + sourceRtk, Path: sourceRtk},
		{ID: "other-skill", Version: "1.0", Source: "local:" + sourceOther, Path: sourceOther},
	}, nil)
	service.manifest.(*fakeManifest).manifest.Global.Targets.AgentSkills = map[agents.AgentID][]string{
		agents.AgentAntigravity: {"rtk", "other-skill"},
	}

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("the first apply: %v", err)
	}
	indexPath := filepath.Join(home, ".gemini", "config", "skills.json")
	readIncludeOnly := func(t *testing.T) []string {
		t.Helper()
		raw, err := os.ReadFile(indexPath)
		if err != nil {
			t.Fatalf("read the index: %v", err)
		}
		var index struct {
			Entries []struct {
				Path        string   `json:"path"`
				IncludeOnly []string `json:"include_only"`
			} `json:"entries"`
		}
		if err := json.Unmarshal(raw, &index); err != nil {
			t.Fatalf("the index does not parse: %v", err)
		}
		if len(index.Entries) != 1 {
			t.Fatalf("the index holds %d entries, want one: %s", len(index.Entries), raw)
		}
		return index.Entries[0].IncludeOnly
	}

	if got := readIncludeOnly(t); len(got) != 2 || got[0] != "other-skill" || got[1] != "rtk" {
		t.Fatalf("the first reconcile held %v, want [other-skill rtk]", got)
	}

	fm := service.manifest.(*fakeManifest)
	fm.manifest.Global.Targets.AgentSkills = map[agents.AgentID][]string{
		agents.AgentAntigravity: []string{"other-skill"},
	}
	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("the second apply: %v", err)
	}
	if got := readIncludeOnly(t); len(got) != 1 || got[0] != "other-skill" {
		t.Fatalf("the reconciled include_only held %v, want [other-skill]", got)
	}

	fm.manifest.Global.Targets.AgentSkills = map[agents.AgentID][]string{
		agents.AgentAntigravity: []string{},
	}
	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("the third apply: %v", err)
	}
	raw, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("read the empty index: %v", err)
	}
	var emptyIndex struct {
		Entries []struct {
			Path        string   `json:"path"`
			IncludeOnly []string `json:"include_only"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(raw, &emptyIndex); err != nil {
		t.Fatalf("the empty index does not parse: %v", err)
	}
	if len(emptyIndex.Entries) != 0 {
		t.Fatalf("the empty reconciled index holds %d entries, want none: %s", len(emptyIndex.Entries), raw)
	}
}
