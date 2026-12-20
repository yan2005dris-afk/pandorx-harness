package jobs_test

import (
	"github.com/yan2005dris-afk/pandorx/internal/jobs"
	"strings"
	"testing"
	"unicode/utf8"
)

func validChildBatchResults() jobs.ChildBatchResults {
	return jobs.ChildBatchResults{
		Schema:  jobs.ChildBatchResultsSchema,
		Outcome: jobs.ChildBatchOutcomeCompleted,
		Units: []jobs.ChildBatchUnit{{
			Ticket: "issue-12", Role: "implementer", Mode: jobs.ChildBatchModePandorx,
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
	decoded, err := jobs.UnmarshalChildBatchResults(payload)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	output := decoded.Units[0].Output
	if decoded.Schema != jobs.ChildBatchResultsSchema || decoded.Units[0].JobID != "job-1" ||
		!utf8.ValidString(output) || strings.ContainsRune(output, '\x00') ||
		utf8.RuneCountInString(output) > 2048 || !strings.HasSuffix(output, "…") {
		t.Fatalf("round trip = %+v", decoded)
	}
}

func TestChildBatchResultsRejectsInvalidPayloads(t *testing.T) {
	for name, mutate := range map[string]func(*jobs.ChildBatchResults){
		"schema":          func(r *jobs.ChildBatchResults) { r.Schema = "v0" },
		"mode":            func(r *jobs.ChildBatchResults) { r.Units[0].Mode = "remote" },
		"external job id": func(r *jobs.ChildBatchResults) { r.Units[0].JobID = "" },
		"native agent id": func(r *jobs.ChildBatchResults) { r.Units[0].Mode = jobs.ChildBatchModeNative },
		"duplicate":       func(r *jobs.ChildBatchResults) { r.Units = append(r.Units, r.Units[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			results := validChildBatchResults()
			mutate(&results)
			if _, err := results.Marshal(); err == nil {
				t.Fatalf("marshal accepted %+v", results)
			}
		})
	}
	if _, err := jobs.UnmarshalChildBatchResults(make([]byte, 600*1024)); err == nil {
		t.Fatal("accepted an oversized payload")
	}
}
