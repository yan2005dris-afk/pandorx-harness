package tui

import (
	"context"
	agents "github.com/yan2005dris-afk/pandorx/internal/agents/domain"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/apply_skills"
)

// stubApply publishes the skills, as the setup does.
type stubApply struct {
	report *apply_skills.Report
	err    error
	calls  int
}

func (s *stubApply) Apply(context.Context) (*apply_skills.Report, error) {
	s.calls++
	return s.report, s.err
}

// TestTheSetupPublishesTheSkillsAndSaysWhatItWrote pins that the setup does
// not stop at having asked: it publishes the skills of the chosen roles
// into the home of the chosen agents, and the screen says what it wrote and
// what it left alone.
//
// A setup that asks and forgets is a setup that asks for nothing.
func TestTheSetupPublishesTheSkillsAndSaysWhatItWrote(t *testing.T) {
	applier := &stubApply{report: &apply_skills.Report{
		Published: []apply_skills.Publication{{
			Agent: agents.AgentClaude, Skill: "rtk",
			Mechanism: "symlink", Target: "/home/person/.claude/skills/rtk",
			Action: apply_skills.ActionWritten,
		}},
		Skipped: []apply_skills.Skipped{{
			Agent: agents.AgentCodex, Skill: "impeccable",
			Reason: "the skill has no body yet",
		}},
	}}

	m := New(nil)
	m.Apply = applier
	m.Screen = ScreenSkills
	m.Detection = Detection{Selected: map[agents.AgentID]bool{
		agents.AgentClaude: true,
	}}
	m.Skills = Skills{Loaded: true, Checklist: Checklist{
		IDs: []string{"rtk"}, Selected: map[string]bool{"rtk": true},
	}}

	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the setup did not start the apply")
	}
	if applier.calls != 0 {
		t.Fatalf("the apply ran %d times before the command did", applier.calls)
	}

	// The command runs the apply and answers with what it did.
	msg := cmd()
	if applier.calls != 1 {
		t.Fatalf("the apply ran %d times, want one", applier.calls)
	}
	up, _ = m.Update(msg)
	m = up.(Model)

	view := m.View()
	if !strings.Contains(view, "rtk") {
		t.Errorf("the screen does not name the skill that was published:\n%s", view)
	}
	if !strings.Contains(view, "enlace") {
		t.Errorf("the screen does not name the mechanism:\n%s", view)
	}
	if !strings.Contains(view, "no se publico") {
		t.Errorf("the screen does not name what was left alone:\n%s", view)
	}
}

// TestTheSetupSaysWhenNoAgentWasChosen pins that a person who chose no
// agent is not shown a failure: there was nothing to publish.
func TestTheSetupSaysWhenNoAgentWasChosen(t *testing.T) {
	applier := &stubApply{err: apply_skills.ErrNoAgentChosen}

	m := New(nil)
	m.Apply = applier
	m.Manifest = &stubManifest{}
	m.Screen = ScreenSkills
	m.Skills.Loaded = true

	up, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = up.(Model)
	if cmd == nil {
		t.Fatal("the setup did not start the apply")
	}
	up, _ = m.Update(cmd())
	m = up.(Model)

	if m.Applying.Err != nil {
		t.Errorf("the setup shows a failure: %v", m.Applying.Err)
	}
	view := m.View()
	if !strings.Contains(view, "no se eligio ningun agente") {
		t.Errorf("the screen does not say that there was nothing to publish:\n%s", view)
	}
}
