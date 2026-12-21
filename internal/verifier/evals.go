package verifier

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

// EvalRunner executes a single eval case and returns its observable transcript.
type EvalRunner interface {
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

// EvalReport aggregates results across an eval suite.
type EvalReport struct {
	Total   int
	Passed  int
	Failed  int
	Results []CaseResult
}

// EvaluateCases runs every case through runner and returns a deterministic Report.
func EvaluateCases(ctx context.Context, runner EvalRunner, cases []Case) (EvalReport, error) {
	if runner == nil {
		return EvalReport{}, fmt.Errorf("evals: runner is required")
	}
	rep := EvalReport{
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
