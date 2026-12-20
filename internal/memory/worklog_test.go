package memory_test

import (
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
)

func TestAnEntryCarriesItsContractAndItsDependencies(t *testing.T) {
	entry := &memory.WorkLogEntry{
		ID:     "w_1",
		Kind:   memory.WorkKindTask,
		Title:  "link a user to a company",
		Status: memory.WorkStatusOpen,
		Contract: &memory.WorkContract{
			Artifact: "api/openapi.yaml",
			Input:    "CreateVinculoRequest",
			Output:   "Vinculo",
		},
		DependsOn: []string{"w_usuarios", "w_empresas"},
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("the entry is not valid: %v", err)
	}
}

func TestAnEntryWithoutAContractStillValidates(t *testing.T) {
	// The entries recorded before the contract existed must keep validating.
	entry := &memory.WorkLogEntry{
		ID:     "w_1",
		Kind:   memory.WorkKindTask,
		Title:  "a task without a contract",
		Status: memory.WorkStatusOpen,
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("the entry is not valid: %v", err)
	}
}

func TestAContractMustDeclareAnInterface(t *testing.T) {
	entry := &memory.WorkLogEntry{
		ID:       "w_1",
		Kind:     memory.WorkKindTask,
		Title:    "a task with an empty contract",
		Status:   memory.WorkStatusOpen,
		Contract: &memory.WorkContract{Artifact: "api/openapi.yaml"},
	}
	if err := entry.Validate(); err == nil {
		t.Error("expected a contract without an input or an output to be refused")
	}
}

func TestAContractRefusesSurroundingWhitespace(t *testing.T) {
	entry := &memory.WorkLogEntry{
		ID:       "w_1",
		Kind:     memory.WorkKindTask,
		Title:    "a task with a padded reference",
		Status:   memory.WorkStatusOpen,
		Contract: &memory.WorkContract{Input: " CreateVinculoRequest"},
	}
	if err := entry.Validate(); err == nil {
		t.Error("expected the padded reference to be refused")
	}
}

func TestTheDependenciesAreWellFormed(t *testing.T) {
	cases := []struct {
		name       string
		dependency string
		dependsOn  []string
	}{
		{"an empty dependency", "", []string{""}},
		{"a padded dependency", " w_2", []string{" w_2"}},
		{"a dependency on itself", "w_1", []string{"w_1"}},
		{"a duplicated dependency", "w_2", []string{"w_2", "w_2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := &memory.WorkLogEntry{
				ID:        "w_1",
				Kind:      memory.WorkKindTask,
				Title:     "a task with a broken dependency",
				Status:    memory.WorkStatusOpen,
				DependsOn: tc.dependsOn,
			}
			if err := entry.Validate(); err == nil {
				t.Error("expected the dependency to be refused")
			}
		})
	}
}

func TestTheContractOfAnEntryIsNotASourceOfTheStateOfTheRun(t *testing.T) {
	// The state of a run belongs to the lineage. The entry keeps its own
	// status, and the contract says nothing about it.
	entry := &memory.WorkLogEntry{
		ID:     "w_1",
		Kind:   memory.WorkKindTask,
		Title:  "a task",
		Status: memory.WorkStatusInProgress,
		Contract: &memory.WorkContract{
			Input:  "CreateVinculoRequest",
			Output: "Vinculo",
		},
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("the entry is not valid: %v", err)
	}
	if entry.Status != memory.WorkStatusInProgress {
		t.Errorf("the status is %q, want the status of the work", entry.Status)
	}
}

func TestTheRoleOfAnEntryIsWellFormed(t *testing.T) {
	valid := []string{"implementer", "orchestrator", "reviewer", "scout", "my.role-1"}
	for _, role := range valid {
		entry := &memory.WorkLogEntry{
			ID:     "w_1",
			Kind:   memory.WorkKindTask,
			Title:  "a task with a role",
			Status: memory.WorkStatusOpen,
			Role:   role,
		}
		if err := entry.Validate(); err != nil {
			t.Errorf("the role %q was refused: %v", role, err)
		}
	}
	invalid := []string{"Implementer", "my role", "-role", "role-", " role"}
	for _, role := range invalid {
		entry := &memory.WorkLogEntry{
			ID:     "w_1",
			Kind:   memory.WorkKindTask,
			Title:  "a task with a broken role",
			Status: memory.WorkStatusOpen,
			Role:   role,
		}
		if err := entry.Validate(); err == nil {
			t.Errorf("the role %q was accepted", role)
		}
	}
}

func TestAnEntryWithoutARoleIsStillValid(t *testing.T) {
	entry := &memory.WorkLogEntry{
		ID:     "w_1",
		Kind:   memory.WorkKindTask,
		Title:  "a task without a role",
		Status: memory.WorkStatusOpen,
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("the entry is not valid: %v", err)
	}
}
