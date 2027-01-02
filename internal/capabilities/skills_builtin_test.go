package capabilities

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheBuiltinPandorxSkillTravelsInsideTheBinary pins that the skill that
// explains how to drive pandorx is not a file the person has to install
// first: its body is in the binary, and the publisher writes the canonical
// copy from it.
func TestTheBuiltinPandorxSkillTravelsInsideTheBinary(t *testing.T) {
	body, ok := BuiltinSkillBody("pandorx")
	if !ok {
		t.Fatal("the body of the pandorx skill is not in the binary")
	}
	text := string(body)
	if !strings.HasPrefix(text, "---\n") {
		t.Error("the builtin body has no frontmatter")
	}
	if !strings.Contains(text, "name: pandorx") {
		t.Error("the builtin body does not name the skill it is")
	}
	if !strings.Contains(text, "description:") {
		t.Error("the builtin body does not say what it is for")
	}
	if !strings.Contains(text, "delegate") {
		t.Error("the builtin body does not talk about the delegation it exists for")
	}
}

// TestTheMenuOffersThePandorxSkill pins that the skill is on the menu and
// says where it comes from.
func TestTheMenuOffersThePandorxSkill(t *testing.T) {
	for _, skill := range BuiltinSkills() {
		if skill.ID != "pandorx" {
			continue
		}
		if skill.Source != "builtin:pandorx" {
			t.Errorf("the skill pandorx comes from %q, want builtin:pandorx", skill.Source)
		}
		if !skill.Recommended {
			t.Error("the skill pandorx is not recommended")
		}
		return
	}
	t.Fatal("the menu does not offer the pandorx skill")
}

// TestOnlyTheBuiltinSkillHasABodyInTheBinary pins that a skill that is not
// builtin does not claim a body that is not there: its body is read from
// disk, and the installer reports it when it is missing.
func TestOnlyTheBuiltinSkillHasABodyInTheBinary(t *testing.T) {
	for _, skill := range BuiltinSkills() {
		if strings.HasPrefix(skill.Source, "builtin:") {
			if _, ok := BuiltinSkillBody(skill.ID); !ok {
				t.Errorf("the builtin skill %q has no body inside the binary", skill.ID)
			}
			continue
		}
		if _, ok := BuiltinSkillBody(skill.ID); ok {
			t.Errorf("the skill %q claims a body inside the binary, but it does not ship one", skill.ID)
		}
	}
}

// TestModularPandorxSkillsAreDefinedAndEmbedded verifies S1 and S2: the 5
// canonical modular skills exist in BuiltinSkills() and ship valid embedded
// SKILL.md bodies with YAML frontmatter, semantic triggers, and CLI examples.
func TestModularPandorxSkillsAreDefinedAndEmbedded(t *testing.T) {
	expected := []struct {
		id      string
		dirID   string
		trigger string
		cli     string
	}{
		{
			id:      "pandorx:delegate",
			dirID:   "pandorx-delegate",
			trigger: "pandorx delegate",
			cli:     "pandorx delegate",
		},
		{
			id:      "pandorx:status",
			dirID:   "pandorx-status",
			trigger: "pandorx status",
			cli:     "pandorx status",
		},
		{
			id:      "pandorx:search",
			dirID:   "pandorx-search",
			trigger: "pandorx memory search",
			cli:     "pandorx memory search",
		},
		{
			id:      "pandorx:sync",
			dirID:   "pandorx-sync",
			trigger: "pandorx sync",
			cli:     "pandorx sync",
		},
		{
			id:      "pandorx:init",
			dirID:   "pandorx-init",
			trigger: "pandorx init",
			cli:     "pandorx init",
		},
	}

	byID := map[string]Skill{}
	for _, s := range BuiltinSkills() {
		byID[s.ID] = s
	}

	for _, tc := range expected {
		t.Run(tc.id, func(t *testing.T) {
			skill, ok := byID[tc.id]
			if !ok {
				t.Fatalf("BuiltinSkills() does not include %q", tc.id)
			}
			if err := skill.Validate(); err != nil {
				t.Fatalf("skill %q failed validation: %v", tc.id, err)
			}
			if skill.Source != "builtin:"+tc.id {
				t.Errorf("skill %q source = %q, want %q", tc.id, skill.Source, "builtin:"+tc.id)
			}
			wantPath := "~/.agents/skills/" + tc.dirID + "/SKILL.md"
			if skill.Path != wantPath {
				t.Errorf("skill %q path = %q, want %q", tc.id, skill.Path, wantPath)
			}

			body, ok := BuiltinSkillBody(tc.id)
			if !ok {
				t.Fatalf("BuiltinSkillBody(%q) returned false", tc.id)
			}
			// Also verify lookup by canonical directory name works.
			if dirBody, dirOK := BuiltinSkillBody(tc.dirID); !dirOK || string(dirBody) != string(body) {
				t.Errorf("BuiltinSkillBody(%q) did not match BuiltinSkillBody(%q)", tc.dirID, tc.id)
			}

			text := string(body)
			for _, fragment := range []string{
				"---\n",
				"name: " + tc.id,
				"description:",
				"trigger: " + tc.trigger,
				"license: Apache-2.0",
				tc.cli,
			} {
				if !strings.Contains(text, fragment) {
					t.Errorf("embedded body of %q missing %q:\n%s", tc.id, fragment, text)
				}
			}
			for _, obsolete := range []string{"list_roles", "task_status", "search_memory", "sync_docs", "remember_project"} {
				if strings.Contains(text, obsolete) {
					t.Errorf("embedded body of %q still documents removed MCP tool %q", tc.id, obsolete)
				}
			}
		})
	}
}

func TestDualModeBuiltinSkillBody(t *testing.T) {
	// Multi-provider mode
	multiBody, ok := BuiltinSkillBodyForMode("pandorx", true)
	if !ok {
		t.Fatalf("expected pandorx skill body in multi-provider mode")
	}
	if strings.Contains(string(multiBody), "pandorx mcp") {
		t.Errorf("multi-provider skill body still documents the removed pandorx mcp command")
	}

	// Single-provider native subagents mode
	nativeBody, ok := BuiltinSkillBodyForMode("pandorx", false)
	if !ok {
		t.Fatalf("expected pandorx skill body in single-provider mode")
	}
	if !strings.Contains(string(nativeBody), "subagentes nativos") {
		t.Errorf("expected single-provider skill body to mention native subagents, got:\n%s", string(nativeBody))
	}
	if strings.Contains(string(nativeBody), "pandorx mcp") {
		t.Errorf("single-provider skill body still documents the removed pandorx mcp command")
	}
}

func TestOperatingInstructionsStayWithinGlobalBudget(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("assets", "pandorx", "OPERATING_INSTRUCTIONS.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	if lines := len(strings.Split(strings.TrimSuffix(text, "\n"), "\n")); lines > 65 {
		t.Fatalf("OPERATING_INSTRUCTIONS.md has %d lines, want at most 65", lines)
	}
	if !strings.Contains(text, "pandorx delegate") {
		t.Fatal("OPERATING_INSTRUCTIONS.md does not show the unified delegate flow")
	}
	if strings.Contains(text, "pandorx worker --concurrency") {
		t.Fatal("OPERATING_INSTRUCTIONS.md still instructs a manual worker command")
	}
	if !strings.Contains(text, "no inicies `pandorx worker`") {
		t.Fatal("OPERATING_INSTRUCTIONS.md does not explicitly discourage manual workers in the normal flow")
	}
	if !strings.Contains(text, "pandorx status <job_id> --watch --json") {
		t.Fatal("OPERATING_INSTRUCTIONS.md does not recommend status --watch for live progress")
	}
	if !strings.Contains(text, "no imprime nada") {
		t.Fatal("OPERATING_INSTRUCTIONS.md does not warn that job wait prints nothing while polling")
	}
}

func TestDelegationSkillsDistinguishWatchFromWait(t *testing.T) {
	for _, id := range []string{"pandorx:status", "pandorx:delegate"} {
		body, ok := BuiltinSkillBody(id)
		if !ok {
			t.Fatalf("BuiltinSkillBody(%q) returned false", id)
		}
		text := string(body)
		if !strings.Contains(text, "--watch") {
			t.Errorf("skill %q does not document status --watch for live progress", id)
		}
		if !strings.Contains(text, "job wait") {
			t.Errorf("skill %q does not document job wait as the blocking final wait", id)
		}
	}
}
