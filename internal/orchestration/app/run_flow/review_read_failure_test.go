package run_flow_test

import (
	"context"
	"strings"
	"testing"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// TestTheDelegatedRunEscalatesWhenTheReviewCannotBeRead covers the case
// where the reviewer answers in prose the engine cannot read.
//
// The review did not pass: it failed to speak. A run that approved it
// would be a run that approved silence, and the bounded correction cycle
// would never fire on a reviewer that writes in paragraphs. The engine
// turns an unreadable review into a critical finding, so the lineage
// escalates and says why.
func TestTheDelegatedRunEscalatesWhenTheReviewCannotBeRead(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "the work", DurationMs: 10},
	}}
	unreadable := run_flow.ProviderResponse{
		Output:             "### [RISK-1 — HIGH] the reindex reports success while indexing nothing",
		FindingsParseError: "no JSON array found in reviewer output",
		DurationMs:         10,
	}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		unreadable, unreadable, unreadable, unreadable, unreadable,
	}}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}

	res, err := run_flow.NewService().RunDelegated(context.Background(),
		delegatedRequest(worker, reviewer, sink, materializer))
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if res.TerminalState != sdomain.StateEscalated {
		t.Fatalf("terminal = %q want escalated", res.TerminalState)
	}

	results := res.Lineage.LensResultsList()
	if len(results) == 0 {
		t.Fatal("the lineage holds no lens result")
	}
	var criticals []orchestration.Finding
	for _, finding := range results[len(results)-1].Findings {
		if finding.Severity == orchestration.SeverityCritical {
			criticals = append(criticals, finding)
		}
	}
	if len(criticals) == 0 {
		t.Fatal("the unreadable review left no critical finding behind")
	}
	for _, finding := range criticals {
		if !strings.Contains(finding.Claim, "no JSON array found") {
			t.Errorf("the critical finding does not name the parse error: %q", finding.Claim)
		}
		if err := finding.Validate(); err != nil {
			t.Errorf("the critical finding does not validate: %v", err)
		}
	}
	if err := res.Receipt.Validate(); err != nil {
		t.Errorf("the receipt does not validate: %v", err)
	}
}

// TestTheDelegatedRunApprovesAReadableReview guards the other side of the
// contract: a review the engine can read is judged on its findings, not
// on the fact that it could be read. A readable review with no findings
// still approves.
func TestTheDelegatedRunApprovesAReadableReview(t *testing.T) {
	worker := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		{Output: "the work", DurationMs: 10},
	}}
	readable := run_flow.ProviderResponse{Output: "[]", DurationMs: 10}
	reviewer := &scriptedProvider{name: "mock", resp: []run_flow.ProviderResponse{
		readable, readable, readable, readable, readable,
	}}
	sink := newMemorySink()
	materializer := &delegatedMaterializer{}

	res, err := run_flow.NewService().RunDelegated(context.Background(),
		delegatedRequest(worker, reviewer, sink, materializer))
	if err != nil {
		t.Fatalf("RunDelegated: %v", err)
	}
	if res.TerminalState != sdomain.StateApproved {
		t.Fatalf("terminal = %q want approved", res.TerminalState)
	}
	for _, result := range res.Lineage.LensResultsList() {
		for _, finding := range result.Findings {
			if finding.Severity == orchestration.SeverityCritical {
				t.Errorf("a readable review produced a critical finding: %+v", finding)
			}
		}
	}
}
