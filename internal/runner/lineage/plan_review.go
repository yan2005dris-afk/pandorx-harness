package lineage

import (
	"fmt"
	"strings"
)

// PlanFinding is one structured observation from an early plan review.
// Each finding references a spec from the draft, identifies the missing
// scenario, and states the expected observable result.
type PlanFinding struct {
	// SpecRef references the spec number from the draft (e.g. "S1", "S2.3").
	SpecRef string `json:"spec_ref"`
	// MissingScenario describes the acceptance criterion or failure scenario
	// that the draft omits or makes ambiguous.
	MissingScenario string `json:"missing_scenario"`
	// ExpectedResult is the observable outcome the plan should address.
	ExpectedResult string `json:"expected_result"`
}

// Validate enforces that a PlanFinding has all required fields.
func (pf PlanFinding) Validate() error {
	if strings.TrimSpace(pf.SpecRef) == "" {
		return fmt.Errorf("plan_finding: spec_ref is required")
	}
	if strings.TrimSpace(pf.MissingScenario) == "" {
		return fmt.Errorf("plan_finding: missing_scenario is required")
	}
	if strings.TrimSpace(pf.ExpectedResult) == "" {
		return fmt.Errorf("plan_finding: expected_result is required")
	}
	return nil
}

// PlanReviewResult holds the structured output of one early plan review pass.
// An empty Findings slice with Valid==true means the review completed and
// found no issues — it is NOT the same as an invalid or failed review.
type PlanReviewResult struct {
	// Valid is true when the review completed and produced parseable output.
	// A false value means the provider failed or returned unparseable output;
	// that draft must NOT be presented as reviewed.
	Valid bool `json:"valid"`
	// Findings lists the observations. An empty slice with Valid==true means
	// a clean review with no findings.
	Findings []PlanFinding `json:"findings"`
	// Error carries the reason when Valid is false.
	Error string `json:"error,omitempty"`
	// Cause is the typed refusal behind Error (for example an exhausted
	// execution budget) so the caller can decide its terminal state. It is
	// never persisted: the lineage keeps the durable outcome.
	Cause error `json:"-"`
}

// Validate checks that all findings are structurally sound.
func (prr PlanReviewResult) Validate() error {
	if !prr.Valid {
		return nil // invalid results don't need further validation
	}
	for i, f := range prr.Findings {
		if err := f.Validate(); err != nil {
			return fmt.Errorf("plan_review_result: findings[%d]: %w", i, err)
		}
	}
	return nil
}
