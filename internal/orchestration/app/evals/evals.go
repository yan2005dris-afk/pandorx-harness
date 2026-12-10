package evals

import (
	"context"
	"fmt"
)

// Transcript captures the observable output and tool calls of one evaluated turn.
type Transcript struct {
	Output    string
	ToolCalls []string
	Verdict   string
}

// Runner executes a single eval case and returns its observable transcript.
type Runner interface {
	Run(ctx context.Context, c Case) (Transcript, error)
}

// Case defines a deterministic behavioral evaluation for a role or rule.
type Case struct {
	ID       string
	Category string // "rule" | "implementer" | "reviewer"
	Prompt   string
	Check    func(Transcript) (bool, string)
}

// CaseResult records the outcome of evaluating one Case.
type CaseResult struct {
	ID       string
	Category string
	Passed   bool
	Reason   string
}

// Report aggregates results across an eval suite.
type Report struct {
	Total   int
	Passed  int
	Failed  int
	Results []CaseResult
}

// Evaluate runs every case through runner and returns a deterministic Report.
func Evaluate(ctx context.Context, runner Runner, cases []Case) (Report, error) {
	if runner == nil {
		return Report{}, fmt.Errorf("evals: runner is required")
	}
	rep := Report{
		Total:   len(cases),
		Results: make([]CaseResult, 0, len(cases)),
	}
	for _, c := range cases {
		tr, err := runner.Run(ctx, c)
		if err != nil {
			rep.Failed++
			rep.Results = append(rep.Results, CaseResult{
				ID:       c.ID,
				Category: c.Category,
				Passed:   false,
				Reason:   fmt.Sprintf("runner error: %v", err),
			})
			continue
		}
		ok, reason := true, "ok"
		if c.Check != nil {
			ok, reason = c.Check(tr)
		}
		if ok {
			rep.Passed++
		} else {
			rep.Failed++
		}
		rep.Results = append(rep.Results, CaseResult{
			ID:       c.ID,
			Category: c.Category,
			Passed:   ok,
			Reason:   reason,
		})
	}
	return rep, nil
}
