package delegation

import (
	"context"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	"strings"
)

// NextTaskOutput is the answer of the next_task tool.
type NextTaskOutput struct {
	// Ticket is the work that is ready, empty when there is none.
	Ticket *NextTaskTicket `json:"ticket,omitempty" jsonschema:"the work that is ready for the role"`
	// Reason says why there is no work, when there is none.
	Reason string `json:"reason,omitempty" jsonschema:"why there is no work ready for the role"`
}

// NextTaskTicket is one ticket offered to the caller.
type NextTaskTicket struct {
	ID       string            `json:"id" jsonschema:"the identifier of the ticket"`
	Title    string            `json:"title" jsonschema:"the short summary of the work"`
	Body     string            `json:"body,omitempty" jsonschema:"the detail a later session needs to continue the work"`
	Role     string            `json:"role,omitempty" jsonschema:"the role that should do the work"`
	Contract *NextTaskContract `json:"contract,omitempty" jsonschema:"what the work takes and what it produces"`
	Spec     *jobs.WorkSpec    `json:"spec,omitempty" jsonschema:"the specification of the work: the context, the objective, the requirements, the acceptance criteria, the tests and the deliverables"`
	// CorrectionBudgetLines is the cap of the correction cycle of the
	// work, in changed lines. Zero means the default of the engine. The
	// orchestrator that receives the work has to know the cap: the work
	// travels with its bound, not only with its description.
	CorrectionBudgetLines int `json:"correction_budget_lines,omitempty" jsonschema:"the cap of the correction cycle of the work, in changed lines (0 = the default of the engine)"`
}

// NextTaskContract is the interface of the work, by reference.
type NextTaskContract struct {
	Artifact string `json:"artifact,omitempty" jsonschema:"the contract artifact of the project that defines the interface"`
	Input    string `json:"input,omitempty" jsonschema:"what the work takes"`
	Output   string `json:"output,omitempty" jsonschema:"what the work produces"`
}

// NextTask selects and records a handoff using the configured project board.
func NextTask(ctx context.Context, cfg Config, role string) (NextTaskOutput, error) {
	if strings.TrimSpace(role) == "" {
		return NextTaskOutput{}, fmt.Errorf("next_task: a role is required")
	}
	if cfg.Board == nil {
		return NextTaskOutput{}, fmt.Errorf("next_task: the server has no board of the project")
	}
	if cfg.Catalog == nil {
		return NextTaskOutput{}, fmt.Errorf("next_task: the server has no catalog to resolve the role against")
	}

	board, err := cfg.Board.Board(ctx)
	if err != nil {
		return NextTaskOutput{}, fmt.Errorf("next_task: read the board: %w", err)
	}

	for _, ticket := range board.Tickets {
		if ticket.Entry.Role != role || !ticket.Ready {
			continue
		}
		// The role has to resolve in the catalog, and the provider it names
		// has to be one this server runs. A ticket nobody can serve is not
		// work that is ready.
		profile, err := cfg.Catalog.GetAgentProfile(ctx, ticket.Entry.Role)
		if err != nil {
			continue
		}
		if _, ok := cfg.Providers[profile.Provider]; !ok {
			continue
		}
		offered, err := handOut(ctx, cfg, ticket)
		if err != nil {
			return NextTaskOutput{}, err
		}
		if offered != nil {
			return NextTaskOutput{Ticket: offered}, nil
		}
	}
	return NextTaskOutput{Reason: fmt.Sprintf("no work is ready for the role %q", role)}, nil
}

// handOut records that the ticket was taken, and returns it as the caller
// receives it.
//
// The hand-out is an entry of the work log that waits for the ticket: the
// ticket is not ready any more, because something waits for it now. The log
// is append-only, so this is how a ticket leaves the ready column without
// anybody rewriting it.
func handOut(ctx context.Context, cfg Config, ticket worklog.BoardTicket) (*NextTaskTicket, error) {
	offered := &NextTaskTicket{
		ID:    ticket.Entry.ID,
		Title: ticket.Entry.Title,
		Body:  ticket.Entry.Body,
		Role:  ticket.Entry.Role,
	}
	if ticket.Entry.Contract != nil {
		offered.Contract = &NextTaskContract{
			Artifact: ticket.Entry.Contract.Artifact,
			Input:    ticket.Entry.Contract.Input,
			Output:   ticket.Entry.Contract.Output,
		}
	}
	// The specification travels with the ticket: the acceptance criteria are
	// what tells an agent that the work is done, without asking.
	offered.Spec = ticket.Entry.Spec
	// And so does the bound of the work.
	offered.CorrectionBudgetLines = ticket.Entry.CorrectionBudgetLines

	entry := &project.WorkLogEntry{
		ID:        project.NewWorkLogEntryID(),
		Kind:      project.WorkKindHandoff,
		Title:     ticket.Entry.Title,
		Body:      fmt.Sprintf("handed out by next_task for the role %q", ticket.Entry.Role),
		Status:    project.WorkStatusInProgress,
		Role:      ticket.Entry.Role,
		DependsOn: []string{ticket.Entry.ID},
		// The hand-out carries the bound of the work too: the entry that
		// says who took it says how much it may correct itself.
		CorrectionBudgetLines: ticket.Entry.CorrectionBudgetLines,
	}
	if cfg.ClaimHandoff != nil {
		claimed, err := cfg.ClaimHandoff(ctx, entry)
		if err != nil || !claimed {
			return nil, err
		}
		return offered, nil
	}
	if _, err := cfg.Board.Record(ctx, entry); err != nil {
		return nil, fmt.Errorf("next_task: record the hand-out: %w", err)
	}
	return offered, nil
}
