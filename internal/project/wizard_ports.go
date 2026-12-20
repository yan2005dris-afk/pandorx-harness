package project

import (
	"context"

	"github.com/yan2005dris-afk/pandorx/internal/jobs"
)

// Proposer turns the facts of a workspace into stage proposals. The inspect
// service of the project context satisfies it.
type Proposer interface {
	// Propose returns one proposal per stage the workspace holds evidence
	// for. A stage without a proposal is asked.
	Propose(ctx context.Context, dir string) ([]StageProposal, error)
}

// Prompter asks the human.
//
// It is the only part of the wizard that talks to a person, so the wizard
// itself stays testable: a scripted prompter replays a session in a test.
type Prompter interface {
	// Confirm shows a proposal the inspector derived, with the evidence it
	// rests on, and asks whether it holds. The human may confirm it or
	// correct it.
	Confirm(ctx context.Context, proposal StageProposal, question Question) (jobs.Answer, error)

	// Ask shows a question and returns the answer.
	Ask(ctx context.Context, question Question) (jobs.Answer, error)
}

// DecisionStore reads and persists the decisions of the profile.
type DecisionStore interface {
	// GetDecision returns the decision stored under id, or (nil, nil) when
	// the stage has no decision yet.
	GetDecision(ctx context.Context, id string) (*Decision, error)

	// PutDecision stores a decision under its ID, replacing the previous
	// one with the same ID.
	PutDecision(ctx context.Context, decision *Decision) error
}
