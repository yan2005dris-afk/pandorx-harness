package skills

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/agents"
	"github.com/yan2005dris-afk/pandorx/internal/capabilities"
)

// TestTheApplyPublishesAllModularPandorxSkills verifies S3 and S4: the 5
// modular pandorx skills (`pandorx:delegate`, `pandorx:status`, `pandorx:search`,
// `pandorx:sync`, `pandorx:init`) alongside the umbrella `pandorx` skill are
// published into `~/.agents/skills/pandorx-<name>/SKILL.md`, synced across
// Claude Code, Antigravity, and OpenCode, verified cleanly, and remain
// idempotent and conflict-safe.
func TestTheApplyPublishesAllModularPandorxSkills(t *testing.T) {
	home := t.TempDir()

	modularIDs := []string{
		"pandorx",
		"pandorx:delegate",
		"pandorx:status",
		"pandorx:search",
		"pandorx:sync",
		"pandorx:init",
	}

	targetAgents := []agents.AgentID{
		agents.AgentClaude,
		agents.AgentAntigravity,
		agents.AgentOpenCode,
	}

	manifest := testManifest(targetAgents, nil, modularIDs)
	service := newTestService(t, home, nil, manifest, capabilities.BuiltinSkills(), capabilities.BuiltinRoles())

	// 1. First Apply: all 6 skills written across all 3 agents.
	report, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("apply modular skills: %v", err)
	}
	if len(report.Skipped) != 0 {
		t.Fatalf("apply skipped unexpectedly: %+v", report.Skipped)
	}
	if want := len(modularIDs) * len(targetAgents); len(report.Published) != want {
		t.Fatalf("published %d skill references, want %d: %+v", len(report.Published), want, report.Published)
	}

	// Verify canonical files under ~/.agents/skills/pandorx-<subcommand>/SKILL.md
	// and ~/.agents/skills/pandorx/SKILL.md.
	expectedDirs := map[string]string{
		"pandorx":          "pandorx",
		"pandorx:delegate": "pandorx-delegate",
		"pandorx:status":   "pandorx-status",
		"pandorx:search":   "pandorx-search",
		"pandorx:sync":     "pandorx-sync",
		"pandorx:init":     "pandorx-init",
	}

	for skillID, dirName := range expectedDirs {
		canonicalPath := filepath.Join(home, ".agents", "skills", dirName, "SKILL.md")
		data, err := os.ReadFile(canonicalPath)
		if err != nil {
			t.Fatalf("read canonical %s at %s: %v", skillID, canonicalPath, err)
		}
		text := string(data)
		if !strings.Contains(text, "name: "+skillID) {
			t.Errorf("canonical %s missing frontmatter name %q:\n%s", skillID, skillID, text)
		}

		// Claude Code symlink: ~/.claude/skills/<dirName>
		claudeLink := filepath.Join(home, ".claude", "skills", dirName)
		if info, err := os.Lstat(claudeLink); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("claude symlink for %s missing or not a symlink at %s: %v", skillID, claudeLink, err)
		}

		// OpenCode symlink: ~/.config/opencode/skills/<dirName>
		openCodeLink := filepath.Join(home, ".config", "opencode", "skills", dirName)
		if info, err := os.Lstat(openCodeLink); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("opencode symlink for %s missing or not a symlink at %s: %v", skillID, openCodeLink, err)
		}
	}

	// Antigravity index: ~/.gemini/config/skills.json must include all canonical directory names.
	indexRaw, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "skills.json"))
	if err != nil {
		t.Fatalf("read antigravity index: %v", err)
	}
	var indexDoc struct {
		Entries []struct {
			Path        string   `json:"path"`
			IncludeOnly []string `json:"include_only"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(indexRaw, &indexDoc); err != nil {
		t.Fatalf("parse antigravity index: %v", err)
	}
	if len(indexDoc.Entries) != 1 {
		t.Fatalf("antigravity index entries = %d, want 1", len(indexDoc.Entries))
	}
	included := map[string]bool{}
	for _, item := range indexDoc.Entries[0].IncludeOnly {
		included[item] = true
	}
	for _, dirName := range expectedDirs {
		if !included[dirName] {
			t.Errorf("antigravity index include_only %v missing %q", indexDoc.Entries[0].IncludeOnly, dirName)
		}
	}

	// 2. Verify passes with zero problems.
	verification, err := service.Verify(context.Background())
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(verification.Problems) != 0 {
		t.Fatalf("verify reported problems: %+v", verification.Problems)
	}

	// 3. Second Apply is idempotent (all unchanged).
	report2, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	for _, pub := range report2.Published {
		if pub.Action != ActionUnchanged {
			t.Errorf("second apply publication %+v action = %q, want %q", pub, pub.Action, ActionUnchanged)
		}
	}

	// 4. External modification detection: editing pandorx-delegate/SKILL.md outside pandorx
	// causes Apply to skip overwriting it and report the conflict.
	delegateCanonical := filepath.Join(home, ".agents", "skills", "pandorx-delegate", "SKILL.md")
	customContent := "---\nname: pandorx:delegate\ndescription: user customized delegate skill\n---\n\n# Custom\n"
	if err := os.WriteFile(delegateCanonical, []byte(customContent), 0o644); err != nil {
		t.Fatalf("write custom content: %v", err)
	}

	report3, err := service.Apply(context.Background(), Request{})
	if err != nil {
		t.Fatalf("third apply after external edit: %v", err)
	}
	foundConflictSkip := false
	for _, sk := range report3.Skipped {
		if sk.Skill == "pandorx:delegate" && strings.Contains(sk.Reason, "changed outside pandorx") {
			foundConflictSkip = true
			break
		}
	}
	if !foundConflictSkip {
		t.Errorf("expected skip for externally modified pandorx:delegate, got skips: %+v", report3.Skipped)
	}
	preserved, err := os.ReadFile(delegateCanonical)
	if err != nil {
		t.Fatalf("read preserved file: %v", err)
	}
	if string(preserved) != customContent {
		t.Errorf("externally modified SKILL.md was overwritten: got %q", string(preserved))
	}
}

func TestPublishCanonicalPreservesResourcesWithoutOverwritingChanges(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".agents", "skills")
	body, err := parseSkill([]byte("---\nname: resource-skill\ndescription: fixture\n---\n\n# Skill\n"))
	if err != nil {
		t.Fatal(err)
	}
	body.Resources = map[string]capabilities.SkillResource{
		"scripts/nested/run.sh": {Content: []byte("#!/bin/sh\necho ok\n"), Mode: 0o755},
		"references/guide.md":   {Content: []byte("guide\n"), Mode: 0o644},
		"assets/diagram.svg":    {Content: []byte("<svg/>\n"), Mode: 0o644},
	}
	service := &Service{}
	undo := &undoList{}
	first, err := service.publishCanonical(Request{}, root, "resource-skill", body, "local:test", nil, undo)
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	for name, resource := range body.Resources {
		path := filepath.Join(filepath.Dir(first.record.Path), filepath.FromSlash(name))
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(resource.Content) {
			t.Errorf("published resource %s = %q, err=%v", name, got, err)
		}
	}

	second, err := service.publishCanonical(Request{}, root, "resource-skill", body, "local:test", &first.record, &undoList{})
	if err != nil || second.action != ActionUnchanged {
		t.Fatalf("second publish = %+v, err=%v; want unchanged", second, err)
	}

	resourcePath := filepath.Join(filepath.Dir(first.record.Path), "references", "guide.md")
	userContent := []byte("edited by user\n")
	if err := os.WriteFile(resourcePath, userContent, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.publishCanonical(Request{}, root, "resource-skill", body, "local:test", &first.record, &undoList{}); err == nil {
		t.Fatal("publish overwrote a changed canonical resource")
	}
	got, err := os.ReadFile(resourcePath)
	if err != nil || string(got) != string(userContent) {
		t.Fatalf("user-edited resource = %q, err=%v", got, err)
	}
}
