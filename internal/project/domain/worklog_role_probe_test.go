package domain_test

import (
	"encoding/json"
	"strings"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// TestTheRoleOfAnEntryIsValidated probes the domain: a malformed role is
// refused and an entry with no role is still valid.
//
// It covers T10 (the role of the ticket).
func TestTheRoleOfAnEntryIsValidated(t *testing.T) {
	invalid := []string{
		"Implementer",      // uppercase
		"implementer role", // a space
		"-implementer",     // a leading dash
		"implementer-",     // a trailing dash
		" implementer",     // a leading space
		"implementer ",     // a trailing space
		".implementer",     // a leading dot
		"implementer.",     // a trailing dot
		"_implementer",     // a leading underscore
		"implementer_",     // a trailing underscore
	}
	for _, role := range invalid {
		entry := &project.WorkLogEntry{
			ID:     "w_1",
			Kind:   project.WorkKindTask,
			Title:  "a task with a broken role",
			Status: project.WorkStatusOpen,
			Role:   role,
		}
		if err := entry.Validate(); err == nil {
			t.Errorf("the role %q was accepted, want a refusal", role)
		} else if !strings.Contains(err.Error(), "invalid role") {
			t.Errorf("the role %q was refused with %q, want a refusal that names the role", role, err)
		}
	}

	valid := []string{"implementer", "orchestrator", "reviewer", "scout", "my.role-1", "team_implementer", "r"}
	for _, role := range valid {
		entry := &project.WorkLogEntry{
			ID:     "w_1",
			Kind:   project.WorkKindTask,
			Title:  "a task with a role",
			Status: project.WorkStatusOpen,
			Role:   role,
		}
		if err := entry.Validate(); err != nil {
			t.Errorf("the role %q was refused: %v", role, err)
		}
	}
}

// TestTheRoleOfAnEntryIsOptional probes the domain: the role is optional, so
// the entries recorded before the role existed stay valid.
//
// It covers T10 (the role of the ticket).
func TestTheRoleOfAnEntryIsOptional(t *testing.T) {
	entry := &project.WorkLogEntry{
		ID:     "w_1",
		Kind:   project.WorkKindTask,
		Title:  "a task without a role",
		Status: project.WorkStatusOpen,
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("the entry is not valid: %v", err)
	}
}

// TestAnEntryCarriesNoStateOfARun probes the domain: the state of a run
// belongs to the lineage, and the entry does not copy it.
//
// It covers S7 (the board is a plan, not a queue).
func TestAnEntryCarriesNoStateOfARun(t *testing.T) {
	entry := &project.WorkLogEntry{
		ID:     "w_1",
		Kind:   project.WorkKindTask,
		Title:  "a task",
		Status: project.WorkStatusOpen,
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, state := range []string{"planning", "implementing", "reviewing", "approved"} {
		if strings.Contains(string(payload), state) {
			t.Errorf("the entry carries the state of a run %q: %s", state, payload)
		}
	}
}
