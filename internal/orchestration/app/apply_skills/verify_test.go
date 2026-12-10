package apply_skills

import (
	"context"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"os"
	"path/filepath"
	"testing"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
)

// TestTheVerificationFindsNothingWrongInAMachineJustPublished pins that the
// verification of a machine that was just published says so: the body is
// there, the link points at it, and the index holds the entry.
func TestTheVerificationFindsNothingWrongInAMachineJustPublished(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifest(
		[]agents.AgentID{agents.AgentClaude, agents.AgentAntigravity},
		nil,
		[]string{"rtk"},
	)
	service := newTestService(t, home, nil, manifest, []governance.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	verification, err := service.Verify(context.Background())
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(verification.Problems) != 0 {
		t.Fatalf("the verification found problems in a machine just published: %+v", verification.Problems)
	}
	if len(verification.OK) == 0 {
		t.Error("the verification says nothing about what it checked")
	}
}

// TestTheVerificationSaysWhenTheBodyWasChangedOutside pins the check that
// tells a body pandorx wrote from one somebody edited afterwards.
func TestTheVerificationSaysWhenTheBodyWasChangedOutside(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifest([]agents.AgentID{agents.AgentCodex}, nil, []string{"rtk"})
	service := newTestService(t, home, nil, manifest, []governance.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("apply: %v", err)
	}

	// Somebody edits the body that pandorx published.
	canonical := filepath.Join(home, ".agents", "skills", "rtk", "SKILL.md")
	if err := os.WriteFile(canonical, []byte("---\nname: rtk\ndescription: mine now\n---\n\n# mine\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	verification, err := service.Verify(context.Background())
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(verification.Problems) != 1 {
		t.Fatalf("the verification found %d problems, want one: %+v", len(verification.Problems), verification.Problems)
	}
	if verification.Problems[0].Check != CheckIntact {
		t.Errorf("the problem is a %q check, want %q", verification.Problems[0].Check, CheckIntact)
	}
}

// TestTheVerificationSaysWhenTheLinkIsGone pins that a reference that
// somebody removed is reported.
func TestTheVerificationSaysWhenTheLinkIsGone(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	writeSkill(t, source, "rtk", "the proxy that cuts the output")

	manifest := testManifest([]agents.AgentID{agents.AgentClaude}, nil, []string{"rtk"})
	service := newTestService(t, home, nil, manifest, []governance.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := os.Remove(filepath.Join(home, ".claude", "skills", "rtk")); err != nil {
		t.Fatalf("remove the link: %v", err)
	}

	verification, err := service.Verify(context.Background())
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(verification.Problems) != 1 {
		t.Fatalf("the verification found %d problems, want one: %+v", len(verification.Problems), verification.Problems)
	}
	if verification.Problems[0].Check != CheckStructural {
		t.Errorf("the problem is a %q check, want %q", verification.Problems[0].Check, CheckStructural)
	}
}

// TestTheVerificationSaysWhenTheBodyIsNotASkill pins the check of the
// content: a body without frontmatter is not a skill that any agent
// recognizes.
func TestTheVerificationSaysWhenTheBodyIsNotASkill(t *testing.T) {
	home := t.TempDir()
	source := filepath.Join(home, "src", "rtk", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(source, []byte("# rtk\n\nno frontmatter here\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	manifest := testManifest([]agents.AgentID{agents.AgentCodex}, nil, []string{"rtk"})
	service := newTestService(t, home, nil, manifest, []governance.Skill{{
		ID: "rtk", Version: "1.0", Source: "local:" + source, Path: source,
	}}, nil)

	// The apply refuses to publish a body that is not a skill.
	if _, err := service.Apply(context.Background(), Request{}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	verification, err := service.Verify(context.Background())
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if len(verification.OK) != 0 {
		t.Errorf("the verification says everything is fine: %+v", verification.OK)
	}
}
