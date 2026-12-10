package worklog

import (
	"context"
	"fmt"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// BoardTicket is one ticket of the board: an entry of the work log with the
// state the board derives from it.
type BoardTicket struct {
	// Entry is the entry of the work log the ticket is.
	Entry project.WorkLogEntry

	// Ready reports whether the ticket can be taken: its work is open and
	// every entry it waits for is done.
	Ready bool

	// Waiting names the dependencies that are not done yet. A dependency that
	// names an entry the log does not hold is waiting forever, and it says so.
	Waiting []string

	// Taken reports that the ticket was handed out: an entry waits for it,
	// so the work is under way and the ticket is not ready any more.
	Taken bool
}

// Board is the work log read as a board.
//
// The board is a view: it derives the readiness from the entries and never
// writes them. The state of a run is not here - it belongs to the lineage,
// and the ticket is the view.
type Board struct {
	// Tickets holds every entry of the log, newest first.
	Tickets []BoardTicket
}

// Board reads the work log as a board.
//
// The readiness of a ticket is derived, never stored: the work is open and
// every entry it waits for is done. The rule belongs to the board, and a
// ticket that is waiting is not blocked by the system - blocking is a
// decision of whoever needs the result now.
func (s *Service) Board(ctx context.Context) (Board, error) {
	if s == nil || s.repository == nil {
		return Board{}, fmt.Errorf("worklog: repository is required")
	}
	entries, err := s.repository.LatestWorkEntries(ctx, "", 0)
	if err != nil {
		return Board{}, fmt.Errorf("worklog: read the board: %w", err)
	}
	statuses := make(map[string]project.WorkStatus, len(entries))
	for _, entry := range entries {
		statuses[entry.ID] = entry.Status
	}
	// A ticket was handed out when a HANDOFF entry waits for it. An ordinary
	// dependency is a plan, not a delivery: a ticket another entry merely
	// depends on was never taken, and it stays ready.
	taken := make(map[string]bool)
	for _, entry := range entries {
		if entry.Kind != project.WorkKindHandoff {
			continue
		}
		for _, dependency := range entry.DependsOn {
			taken[dependency] = true
		}
	}

	board := Board{Tickets: make([]BoardTicket, 0, len(entries))}
	for _, entry := range entries {
		// A handoff is the record of a delivery, not a ticket of the board.
		if entry.Kind == project.WorkKindHandoff {
			continue
		}
		ticket := BoardTicket{Entry: entry, Taken: taken[entry.ID]}
		if entry.Status == project.WorkStatusOpen {
			waiting := []string{}
			for _, dependency := range entry.DependsOn {
				if statuses[dependency] != project.WorkStatusDone {
					waiting = append(waiting, dependency)
				}
			}
			ticket.Waiting = waiting
			ticket.Ready = len(waiting) == 0 && !taken[entry.ID]
		}
		board.Tickets = append(board.Tickets, ticket)
	}
	return board, nil
}
