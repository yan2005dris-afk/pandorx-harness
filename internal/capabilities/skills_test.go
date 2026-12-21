package capabilities

import (
	"strings"
	"testing"
)

// TestTheShippedSkillsSayWhereTheirBodyIs pins that a skill pandorx ships
// says where its SKILL.md is. A skill without a body cannot be published, and
// the menu offers a skill that can never land in an agent as a dead promise.
func TestTheShippedSkillsSayWhereTheirBodyIs(t *testing.T) {
	skills := BuiltinSkills()
	byID := map[string]Skill{}
	for _, skill := range skills {
		byID[skill.ID] = skill
	}

	rtk, ok := byID["rtk"]
	if !ok {
		t.Fatalf("the menu does not offer rtk: %v", byID)
	}
	if rtk.Path == "" {
		t.Error("rtk does not say where its SKILL.md is")
	}
	if !strings.HasSuffix(rtk.Path, "SKILL.md") {
		t.Errorf("rtk points at %q, want a SKILL.md", rtk.Path)
	}
	if !strings.HasPrefix(rtk.Path, "~/") && !strings.HasPrefix(rtk.Path, "/") {
		t.Errorf("rtk points at %q, want an absolute place or the home", rtk.Path)
	}
	if rtk.Source == "" {
		t.Error("rtk does not say where it comes from")
	}
	if !rtk.Recommended {
		t.Error("rtk is transversal, it is not recommended")
	}
}

// TestTheShippedSkillsAreValid pins that the menu pandorx ships can be
// registered as it is: a skill that fails its own validation is a skill the
// catalog cannot hold.
func TestTheShippedSkillsAreValid(t *testing.T) {
	for _, skill := range BuiltinSkills() {
		if err := skill.Validate(); err != nil {
			t.Errorf("the shipped skill %q is not valid: %v", skill.ID, err)
		}
	}
}

// TestTheRemoteSkillsDoNotPretendToHaveABody pins that a remote skill
// without a local body does not invent a Path. A skill that comes from a
// package the person installs has no file yet: inventing a path for it would
// send the installer looking for something that is not there.
//
// However, a skill whose body the person already has on disk can declare its
// Path even if it comes from a package source. That is how the TUI can tell
// whether it is installed. The rule is only: if Path is set, it must point at
// a SKILL.md in an absolute place or the home.
func TestTheRemoteSkillsDoNotPretendToHaveABody(t *testing.T) {
	for _, skill := range BuiltinSkills() {
		if skill.Source == "" {
			continue
		}
		if strings.HasPrefix(skill.Source, "local:") {
			continue
		}
		if strings.HasPrefix(skill.Source, "builtin:") {
			// A builtin skill ships inside the binary: there is nothing to
			// install, so it has no recipe.
			continue
		}
		if skill.Path == "" {
			continue
		}
		if !strings.HasSuffix(skill.Path, "SKILL.md") {
			t.Errorf("the remote skill %q points at %q, want a SKILL.md", skill.ID, skill.Path)
		}
		if !strings.HasPrefix(skill.Path, "~/") && !strings.HasPrefix(skill.Path, "/") {
			t.Errorf("the remote skill %q points at %q, want an absolute place or the home", skill.ID, skill.Path)
		}
		if skill.ProviderMetadata["install"] == "" {
			t.Errorf("the remote skill %q does not say how it is installed", skill.ID)
		}
	}
}
