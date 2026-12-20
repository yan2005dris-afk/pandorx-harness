//go:build linux || darwin

package ipc

import (
	"errors"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/pdd"
)

// TestStudioRunPhaseDecisions pins the phase table: every board column maps to
// one existing role, a human stage stops, and an unknown column fails closed.
func TestStudioRunPhaseDecisions(t *testing.T) {
	for _, test := range []struct {
		status pdd.TaskStatus
		role   string
	}{
		{pdd.TaskStatusPlan, "orchestrator"},
		{pdd.TaskStatusProgress, "implementer"},
		{pdd.TaskStatusReview, "reviewer"},
	} {
		role, err := studioRunDecisionFor(test.status)
		if err != nil || role != test.role {
			t.Fatalf("decision for %q = %q, %v; want %q", test.status, role, err, test.role)
		}
	}
	if _, err := studioRunDecisionFor(pdd.TaskStatusDone); !errors.Is(err, errHumanApprovalRequired) {
		t.Fatalf("decision for done = %v, want the human approval stop", err)
	}
	if _, err := studioRunDecisionFor(pdd.TaskStatus("archived")); !errors.Is(err, errUnmappedPhase) {
		t.Fatalf("decision for an unknown column = %v, want errUnmappedPhase", err)
	}
}

// TestStudioRunPhaseTableIsData proves the open/closed shape: a new board
// column is a new table entry, and the lookup logic does not change.
func TestStudioRunPhaseTableIsData(t *testing.T) {
	extended := make(map[pdd.TaskStatus]studioRunDecision, len(studioRunPhases)+2)
	for status, decision := range studioRunPhases {
		extended[status] = decision
	}
	// A new work column reuses an existing role.
	extended[pdd.TaskStatus("QA")] = studioRunDecision{Role: "reviewer"}
	if decision, err := lookupStudioRunDecision(extended, "QA"); err != nil || decision.Role != "reviewer" {
		t.Fatalf("QA decision = %+v, %v; want the reviewer role", decision, err)
	}
	// A human-only column is a stop, not a new role.
	extended[pdd.TaskStatus("blocked")] = studioRunDecision{Stop: errHumanApprovalRequired}
	if decision, err := lookupStudioRunDecision(extended, "blocked"); err != nil || !errors.Is(decision.Stop, errHumanApprovalRequired) {
		t.Fatalf("blocked decision = %+v, %v; want the human stop", decision, err)
	}
	// A column nobody mapped still fails closed.
	if _, err := lookupStudioRunDecision(extended, "archived"); !errors.Is(err, errUnmappedPhase) {
		t.Fatalf("unmapped column = %v, want errUnmappedPhase", err)
	}
}
