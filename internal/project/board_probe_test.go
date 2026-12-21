package project

import (
	"context"
	"strings"
	"testing"
)

// recordingRepository is a work log that counts the calls the board makes, so
// a write shows up as a write.
type recordingRepository struct {
	entries []WorkLogEntry
	appends int
	puts    int
}

func (r *recordingRepository) AppendWorkEntry(_ context.Context, entry *WorkLogEntry) (*WorkLogEntry, error) {
	r.appends++
	stored := *entry
	r.entries = append(r.entries, stored)
	return &stored, nil
}

func (r *recordingRepository) LatestWorkEntries(_ context.Context, _ WorkKind, _ int) ([]WorkLogEntry, error) {
	out := []WorkLogEntry{}
	for i := len(r.entries) - 1; i >= 0; i-- {
		out = append(out, r.entries[i])
	}
	return out, nil
}

func (r *recordingRepository) LatestOpenEntry(_ context.Context, _ WorkKind) (*WorkLogEntry, error) {
	return nil, nil
}

func (r *recordingRepository) PutState(_ context.Context, _ *ProjectState) error {
	r.puts++
	return nil
}

func (r *recordingRepository) GetState(_ context.Context) (*ProjectState, error) {
	return nil, nil
}

func boardEntry(id string, status WorkStatus, dependsOn ...string) WorkLogEntry {
	return WorkLogEntry{
		ID:        id,
		Kind:      WorkKindTask,
		Title:     id,
		Status:    status,
		DependsOn: dependsOn,
	}
}

// TestTheBoardDerivesTheReadinessOfATicket probes the readiness rule: the
// work is open and every entry it waits for is done.
//
// It covers T10 (the board, with the readiness derived from the entries).
func TestTheBoardDerivesTheReadinessOfATicket(t *testing.T) {
	repository := &recordingRepository{entries: []WorkLogEntry{
		boardEntry("wl_done", WorkStatusDone),
		boardEntry("wl_open_alone", WorkStatusOpen),
		boardEntry("wl_open_waiting", WorkStatusOpen, "wl_running"),
		boardEntry("wl_open_ready", WorkStatusOpen, "wl_done"),
		boardEntry("wl_running", WorkStatusInProgress),
		boardEntry("wl_blocked", WorkStatusBlocked),
	}}
	board, err := NewWorkLogService(repository).Board(context.Background())
	if err != nil {
		t.Fatalf("Board: %v", err)
	}

	ready := map[string]bool{}
	waiting := map[string]string{}
	for _, ticket := range board.Tickets {
		ready[ticket.Entry.ID] = ticket.Ready
		waiting[ticket.Entry.ID] = strings.Join(ticket.Waiting, ",")
	}
	want := map[string]struct {
		ready   bool
		waiting string
	}{
		"wl_open_alone":   {true, ""},
		"wl_open_ready":   {true, ""},
		"wl_open_waiting": {false, "wl_running"},
		"wl_running":      {false, ""},
		"wl_blocked":      {false, ""},
		"wl_done":         {false, ""},
	}
	for id, expectation := range want {
		if ready[id] != expectation.ready {
			t.Errorf("the ticket %q is ready=%v, want %v", id, ready[id], expectation.ready)
		}
		if waiting[id] != expectation.waiting {
			t.Errorf("the ticket %q waits for %q, want %q", id, waiting[id], expectation.waiting)
		}
	}
}

// TestTheBoardOfATicketThatWaitsForAnAbsentEntry probes the rule: a
// dependency that names an entry the log does not hold is waiting forever, and
// the board says so.
//
// It covers T10 (the board, with the readiness derived from the entries).
func TestTheBoardOfATicketThatWaitsForAnAbsentEntry(t *testing.T) {
	repository := &recordingRepository{entries: []WorkLogEntry{
		boardEntry("wl_open", WorkStatusOpen, "wl_absent"),
	}}
	board, err := NewWorkLogService(repository).Board(context.Background())
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	if len(board.Tickets) != 1 {
		t.Fatalf("the board holds %d tickets, want 1", len(board.Tickets))
	}
	ticket := board.Tickets[0]
	if ticket.Ready {
		t.Errorf("the ticket that waits for an absent entry is ready: %+v", ticket)
	}
	if len(ticket.Waiting) != 1 || ticket.Waiting[0] != "wl_absent" {
		t.Errorf("the ticket waits for %v, want [wl_absent]", ticket.Waiting)
	}
}

// TestTheBoardNeverWritesTheLog probes the rule: the board is a view, so
// reading it appends nothing and stores no state.
//
// It covers T10 (the board, with the readiness derived from the entries).
func TestTheBoardNeverWritesTheLog(t *testing.T) {
	repository := &recordingRepository{entries: []WorkLogEntry{
		boardEntry("wl_done", WorkStatusDone),
		boardEntry("wl_open", WorkStatusOpen, "wl_done"),
	}}
	for i := 0; i < 3; i++ {
		if _, err := NewWorkLogService(repository).Board(context.Background()); err != nil {
			t.Fatalf("Board: %v", err)
		}
	}
	if repository.appends != 0 {
		t.Errorf("the board appended %d entries, want none", repository.appends)
	}
	if repository.puts != 0 {
		t.Errorf("the board stored the state %d times, want none", repository.puts)
	}
}

// TestTheBoardHoldsEveryEntryExactlyOnce probes the rule: every entry of the
// log is a ticket of the board, and a ticket is never duplicated.
//
// It covers T10 (the board, read from the work log).
func TestTheBoardHoldsEveryEntryExactlyOnce(t *testing.T) {
	repository := &recordingRepository{entries: []WorkLogEntry{
		boardEntry("wl_a", WorkStatusOpen),
		boardEntry("wl_b", WorkStatusInProgress),
		boardEntry("wl_c", WorkStatusDone),
		boardEntry("wl_d", WorkStatusBlocked),
	}}
	board, err := NewWorkLogService(repository).Board(context.Background())
	if err != nil {
		t.Fatalf("Board: %v", err)
	}
	seen := map[string]int{}
	for _, ticket := range board.Tickets {
		seen[ticket.Entry.ID]++
	}
	for _, id := range []string{"wl_a", "wl_b", "wl_c", "wl_d"} {
		if seen[id] != 1 {
			t.Errorf("the ticket %q appears %d times, want exactly 1", id, seen[id])
		}
	}
	if len(board.Tickets) != len(repository.entries) {
		t.Errorf("the board holds %d tickets, want %d", len(board.Tickets), len(repository.entries))
	}
}
