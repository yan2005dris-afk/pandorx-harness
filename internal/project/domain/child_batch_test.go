package domain_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

func validChildBatchResults() project.ChildBatchResults {
	return project.ChildBatchResults{
		Schema:  project.ChildBatchResultsSchema,
		Outcome: project.ChildBatchOutcomeCompleted,
		Units: []project.ChildBatchUnit{{
			Ticket: "issue-12", Role: "implementer", Mode: project.ChildBatchModePandorx,
			JobID: "job-1", LineageID: "lineage-1", State: "done", Output: "verified",
		}},
	}
}

func TestChildBatchResultsRoundTripBoundsAndSanitizes(t *testing.T) {
	results := validChildBatchResults()
	results.Units[0].Output = strings.Repeat("x", 5000) + "\x00"
	payload, err := results.Marshal()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	decoded, err := project.UnmarshalChildBatchResults(payload)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	output := decoded.Units[0].Output
	if decoded.Schema != project.ChildBatchResultsSchema || decoded.Units[0].JobID != "job-1" ||
		!utf8.ValidString(output) || strings.ContainsRune(output, '\x00') ||
		utf8.RuneCountInString(output) > 2048 || !strings.HasSuffix(output, "…") {
		t.Fatalf("round trip = %+v", decoded)
	}
}

func TestChildBatchResultsRejectsInvalidPayloads(t *testing.T) {
	for name, mutate := range map[string]func(*project.ChildBatchResults){
		"schema":          func(r *project.ChildBatchResults) { r.Schema = "v0" },
		"mode":            func(r *project.ChildBatchResults) { r.Units[0].Mode = "remote" },
		"external job id": func(r *project.ChildBatchResults) { r.Units[0].JobID = "" },
		"native agent id": func(r *project.ChildBatchResults) { r.Units[0].Mode = project.ChildBatchModeNative },
		"duplicate":       func(r *project.ChildBatchResults) { r.Units = append(r.Units, r.Units[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			results := validChildBatchResults()
			mutate(&results)
			if _, err := results.Marshal(); err == nil {
				t.Fatalf("marshal accepted %+v", results)
			}
		})
	}
	if _, err := project.UnmarshalChildBatchResults(make([]byte, 600*1024)); err == nil {
		t.Fatal("accepted an oversized payload")
	}
}
