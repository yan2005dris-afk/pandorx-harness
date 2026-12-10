package worklog

import (
	"context"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// S7: a ticket that was not handed out is still ready.
//
// The work log records dependencies: B may wait for A. That is a plan, not a
// hand-out. A ticket that another entry merely depends on was never taken,
// so it stays ready and the board does not label it "handed out".
//
// The hand-out and the ordinary dependency have to be told apart. A fix that
// marks the hand-out entry itself -a kind of its own, a tag, a marker- keeps
// both cases right.
func TestProbeATicketWithADependencyWasNotHandedOut(t *testing.T) {
	repository := &recordingRepository{entries: []project.WorkLogEntry{
		boardEntry("wl_first", project.WorkStatusOpen),
		boardEntry("wl_second", project.WorkStatusOpen, "wl_first"),
	}}
	board, err := NewService(repository).Board(context.Background())
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	for _, ticket := range board.Tickets {
		if ticket.Entry.ID != "wl_first" {
			continue
		}
		if ticket.Taken {
			t.Errorf("the ticket was labelled handed out: nothing took it")
		}
		if !ticket.Ready {
			t.Errorf("the ticket is not ready: it is open and it waits for nothing")
		}
	}
}
