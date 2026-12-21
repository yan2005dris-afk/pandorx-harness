package project

import (
	"context"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
)

// Service runs the wizard over a workspace.
type WizardService struct {
	proposer Proposer
	prompter Prompter
	store    DecisionStore
}

// NewService wires the wizard.
func NewWizardService(proposer Proposer, prompter Prompter, store DecisionStore) *WizardService {
	return &WizardService{proposer: proposer, prompter: prompter, store: store}
}

// Result is what the wizard produced.
type WizardResult struct {
	// Profile holds the decision of every stage, in wizard order.
	Profile []Decision `json:"profile"`

	// Derived holds the stages the inspector proposed and the human
	// confirmed.
	Derived []Stage `json:"derived"`

	// Asked holds the stages the inspector could not answer.
	Asked []Stage `json:"asked"`

	// Skipped holds the stages that already had a decision in the store
	// and were not asked again.
	Skipped []Stage `json:"skipped"`
}

// Run resolves every stage of the workspace in dir and stores the answers.
func (s *WizardService) Run(ctx context.Context, dir string) (*WizardResult, error) {
	return s.run(ctx, dir, false)
}

// Reconfigure asks for every stage again and replaces its stored decision.
func (s *WizardService) Reconfigure(ctx context.Context, dir string) (*WizardResult, error) {
	return s.run(ctx, dir, true)
}

func (s *WizardService) run(ctx context.Context, dir string, reconfigure bool) (*WizardResult, error) {
	if s == nil || s.proposer == nil || s.prompter == nil || s.store == nil {
		return nil, fmt.Errorf("wizard: proposer, prompter and store are required")
	}
	if dir == "" {
		return nil, fmt.Errorf("wizard: directory is required")
	}

	proposals, err := s.proposer.Propose(ctx, dir)
	if err != nil {
		return nil, fmt.Errorf("wizard: propose: %w", err)
	}
	byStage := make(map[Stage]StageProposal, len(proposals))
	for _, proposal := range proposals {
		byStage[proposal.Stage] = proposal
	}

	result := &WizardResult{Profile: []Decision{}}
	for _, stage := range Stages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key, err := StageKey(stage)
		if err != nil {
			return nil, fmt.Errorf("wizard: %s: %w", stage, err)
		}
		existing, err := s.store.GetDecision(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("wizard: read %s: %w", stage, err)
		}
		if existing != nil && !reconfigure {
			result.Profile = append(result.Profile, *existing)
			result.Skipped = append(result.Skipped, stage)
			continue
		}

		question, ok := QuestionFor(stage)
		if !ok {
			return nil, fmt.Errorf("wizard: no question for stage %q", stage)
		}

		var (
			answer   jobs.Answer
			source   Provenance
			proposal StageProposal
			derived  bool
		)
		if candidate, found := byStage[stage]; found {
			proposal = candidate
			derived = true
			source = ProvenanceConfirmed
			answer, err = s.prompter.Confirm(ctx, candidate, question)
		} else {
			source = ProvenanceUser
			answer, err = s.prompter.Ask(ctx, question)
		}
		if err != nil {
			return nil, fmt.Errorf("wizard: %s: %w", stage, err)
		}

		option, ok := question.Find(answer.Option)
		if !ok {
			return nil, fmt.Errorf("wizard: %s: unknown option %q", stage, answer.Option)
		}

		followUps, err := s.askFollowUp(ctx, question, answer)
		if err != nil {
			return nil, fmt.Errorf("wizard: %s: %w", stage, err)
		}

		decision, err := buildDecision(stage, question, option, answer, followUps, source, proposal)
		if err != nil {
			return nil, fmt.Errorf("wizard: %s: %w", stage, err)
		}
		if err := s.store.PutDecision(ctx, decision); err != nil {
			return nil, fmt.Errorf("wizard: store %s: %w", stage, err)
		}

		result.Profile = append(result.Profile, *decision)
		if derived {
			result.Derived = append(result.Derived, stage)
		} else {
			result.Asked = append(result.Asked, stage)
		}
	}
	return result, nil
}

// askFollowUp asks every conditional question of the chosen option, when the
// option has any. A business-critical stage can carry several follow-ups
// (for example protected-contracts plus justification plus guardrails).
func (s *WizardService) askFollowUp(ctx context.Context, question Question, answer jobs.Answer) ([]FollowUpAnswer, error) {
	option, ok := question.Find(answer.Option)
	if !ok || len(option.FollowUps) == 0 {
		return nil, nil
	}
	var followUps []FollowUpAnswer
	for _, followUp := range option.FollowUps {
		given, err := s.prompter.Ask(ctx, *followUp)
		if err != nil {
			return nil, fmt.Errorf("follow up %q: %w", followUp.ID, err)
		}
		chosen, ok := followUp.Find(given.Option)
		if !ok {
			return nil, fmt.Errorf("follow up %q: unknown option %q", followUp.ID, given.Option)
		}
		followUps = append(followUps, FollowUpAnswer{
			QuestionID: followUp.ID,
			Question:   followUp.Text,
			Option:     chosen.Letter,
			Label:      chosen.Label,
			Detail:     given.Other,
		})
	}
	return followUps, nil
}

// buildDecision assembles the decision of a stage.
func buildDecision(
	stage Stage,
	question Question,
	option Option,
	answer jobs.Answer,
	followUps []FollowUpAnswer,
	source Provenance,
	proposal StageProposal,
) (*Decision, error) {
	key, err := StageKey(stage)
	if err != nil {
		return nil, err
	}
	title := option.Label
	if answer.Other != "" {
		title = option.Label + " " + answer.Other
	}
	evidence := []string(nil)
	if source != ProvenanceUser {
		evidence = proposal.Evidence
	}
	decision := &Decision{
		ID:        key,
		Category:  CategoryDecision,
		Stage:     stage,
		Option:    option.Letter,
		Title:     title,
		Content:   renderContent(stage, question, option, answer, followUps, source, evidence),
		Source:    source,
		Evidence:  evidence,
		FollowUps: followUps,
	}
	// Map KDD follow-up answers onto the decision's business fields. The
	// QuestionID tells which decision field a follow-up answer feeds.
	for _, fu := range followUps {
		switch fu.QuestionID {
		case "scope_mvp.justification", "data_architecture.justification", "auth_security.justification":
			decision.Justification = fu.Detail
		case "scope_mvp.guardrails", "data_architecture.guardrails", "auth_security.guardrails":
			for _, line := range strings.Split(fu.Detail, "\n") {
				if line = strings.TrimSpace(line); line != "" {
					decision.Guardrails = append(decision.Guardrails, line)
				}
			}
		}
	}
	// When the decision was confirmed from an inspector proposal, inherit
	// the proposal's KDD knowledge unless the human overrode it through a
	// follow-up answer.
	if source == ProvenanceConfirmed {
		if decision.Justification == "" && proposal.Justification != "" {
			decision.Justification = proposal.Justification
		}
		if len(decision.Guardrails) == 0 && len(proposal.Guardrails) > 0 {
			decision.Guardrails = proposal.Guardrails
		}
	}
	if err := decision.Validate(); err != nil {
		return nil, err
	}
	return decision, nil
}

// renderContent writes the markdown body of a decision. It is the text the
// human readable mirror of ADR 0007 shows.
func renderContent(
	stage Stage,
	question Question,
	option Option,
	answer jobs.Answer,
	followUps []FollowUpAnswer,
	source Provenance,
	evidence []string,
) string {
	lines := []string{
		fmt.Sprintf("**%s**", question.Title),
		"",
		fmt.Sprintf("- Question: %s", question.Text),
		fmt.Sprintf("- Answer: %s — %s", option.Letter, option.Label),
	}
	if answer.Other != "" {
		lines = append(lines, fmt.Sprintf("- Detail: %s", answer.Other))
	}
	lines = append(lines, fmt.Sprintf("- Source: %s", source))
	if len(evidence) > 0 {
		lines = append(lines, "- Evidence:")
		for _, item := range evidence {
			lines = append(lines, "  - "+item)
		}
	}
	for _, followUp := range followUps {
		lines = append(lines, "", fmt.Sprintf("**%s**", followUp.Question))
		lines = append(lines, "", fmt.Sprintf("- Answer: %s — %s", followUp.Option, followUp.Label))
		if followUp.Detail != "" {
			lines = append(lines, "- Detail: "+followUp.Detail)
		}
		// KDD fields: surface justification and guardrails as binding
		// constraints in the decision body.
		switch followUp.QuestionID {
		case "scope_mvp.justification", "data_architecture.justification", "auth_security.justification":
			lines = append(lines, "- Justificación de negocio: "+followUp.Detail)
		case "scope_mvp.guardrails", "data_architecture.guardrails", "auth_security.guardrails":
			lines = append(lines, "- Guardrails para la IA:")
			for _, line := range strings.Split(followUp.Detail, "\n") {
				if line = strings.TrimSpace(line); line != "" {
					lines = append(lines, "  - "+line)
				}
			}
		}
	}
	return strings.Join(lines, "\n")
}
