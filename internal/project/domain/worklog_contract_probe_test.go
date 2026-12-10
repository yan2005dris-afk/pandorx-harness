package domain_test

import (
	"reflect"
	"strings"
	"testing"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// TestTheContractAndTheDependenciesAreWellFormed covers the validation of
// the entry: every broken shape of the contract and of the dependencies is
// refused, and an entry that declares nothing is still valid.
func TestTheProbeTheContractAndTheDependenciesAreWellFormed(t *testing.T) {
	cases := []struct {
		name        string
		contract    *project.WorkContract
		dependsOn   []string
		wantRefused bool
	}{
		{name: "a contract with neither an input nor an output", contract: &project.WorkContract{Artifact: "api/openapi.yaml"}, wantRefused: true},
		{name: "a contract input with surrounding whitespace", contract: &project.WorkContract{Input: " CreateVinculoRequest"}, wantRefused: true},
		{name: "a contract output with surrounding whitespace", contract: &project.WorkContract{Output: "Vinculo "}, wantRefused: true},
		{name: "a contract artifact with surrounding whitespace", contract: &project.WorkContract{Artifact: " api/openapi.yaml", Input: "In"}, wantRefused: true},
		{name: "an empty dependency", dependsOn: []string{""}, wantRefused: true},
		{name: "a padded dependency", dependsOn: []string{" w_2"}, wantRefused: true},
		{name: "a dependency on itself", dependsOn: []string{"w_1"}, wantRefused: true},
		{name: "a duplicated dependency", dependsOn: []string{"w_2", "w_2"}, wantRefused: true},
		{name: "no contract and no dependencies", wantRefused: false},
		{name: "a complete contract and two dependencies", contract: &project.WorkContract{Artifact: "api/openapi.yaml", Input: "CreateVinculoRequest", Output: "Vinculo"}, dependsOn: []string{"w_2", "w_3"}, wantRefused: false},
		{name: "a contract with only an input", contract: &project.WorkContract{Input: "CreateVinculoRequest"}, wantRefused: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			entry := &project.WorkLogEntry{
				ID:        "w_1",
				Kind:      project.WorkKindTask,
				Title:     "a unit of work",
				Status:    project.WorkStatusOpen,
				Contract:  tc.contract,
				DependsOn: tc.dependsOn,
			}
			err := entry.Validate()
			if tc.wantRefused && err == nil {
				t.Error("expected the entry to be refused")
			}
			if !tc.wantRefused && err != nil {
				t.Errorf("expected the entry to be valid: %v", err)
			}
		})
	}
}

// TestTheContractCarriesReferencesAndNotCopies covers the rule that the
// references are never copies: the contract names the artifact and what the
// work takes and produces, and it holds nothing of the content itself.
func TestTheProbeTheContractCarriesReferencesAndNotCopies(t *testing.T) {
	entry := &project.WorkLogEntry{
		ID:     "w_1",
		Kind:   project.WorkKindTask,
		Title:  "a unit of work",
		Status: project.WorkStatusOpen,
		Contract: &project.WorkContract{
			Artifact: "api/openapi.yaml",
			Input:    "components.schemas.CreateVinculoRequest",
			Output:   "components.schemas.Vinculo",
		},
	}
	if err := entry.Validate(); err != nil {
		t.Fatalf("the entry is not valid: %v", err)
	}
	contract := entry.Contract
	if contract.Artifact != "api/openapi.yaml" {
		t.Errorf("the artifact is %q, want the reference to the artifact", contract.Artifact)
	}
	// The reference is a path into the artifact, not the artifact.
	if strings.Contains(contract.Input, "\n") || strings.Contains(contract.Output, "\n") {
		t.Error("the contract holds content instead of a reference into the artifact")
	}
	// The domain type carries three reference fields and nothing else.
	contractType := reflect.TypeOf(project.WorkContract{})
	if contractType.NumField() != 3 {
		t.Errorf("the contract carries %d fields, want three references", contractType.NumField())
	}
	for i := 0; i < contractType.NumField(); i++ {
		if contractType.Field(i).Type.Kind() != reflect.String {
			t.Errorf("the field %s is not a reference", contractType.Field(i).Name)
		}
	}
}

// TestTheEntryDoesNotCarryTheStateOfTheRun covers the rule that the state of
// a run belongs to the lineage: the entry gained no field that copies it,
// and the status of the entry still says only whether the work is open.
func TestTheProbeTheEntryDoesNotCarryTheStateOfTheRun(t *testing.T) {
	runStates := []string{"planning", "implementing", "reviewing", "approved"}
	entryType := reflect.TypeOf(project.WorkLogEntry{})
	for i := 0; i < entryType.NumField(); i++ {
		field := entryType.Field(i)
		for _, state := range runStates {
			if strings.Contains(strings.ToLower(field.Name), state) {
				t.Errorf("the field %q carries the state of the run", field.Name)
			}
		}
	}
	// The statuses of the entry are the statuses of the work.
	for _, status := range []project.WorkStatus{project.WorkStatusOpen, project.WorkStatusInProgress, project.WorkStatusDone, project.WorkStatusBlocked} {
		entry := &project.WorkLogEntry{ID: "w_1", Kind: project.WorkKindTask, Title: "a unit of work", Status: status}
		if err := entry.Validate(); err != nil {
			t.Errorf("the status %q is not valid: %v", status, err)
		}
	}
}
