package domain

// ExecutionEntry is the consumption of one sealed step as the ledger sees it:
// the own token estimate, the provider cost and whether it was measured.
// StepID keeps a step counted once when seed and lineage overlap (D2).
type ExecutionEntry struct {
	StepID          string
	EstimatedTokens int
	CostUSD         float64
	CostMeasured    bool
}

// ExecutionUsage aggregates one execution. A step without an own estimate
// makes the token total a lower bound and raises Unverified: unknown is never
// read as zero (D2/D3). CostMeasured counts the steps that measured cost, so
// CostUSD is only a sum when it is positive. Turns count sealed steps.
type ExecutionUsage struct {
	Tokens       int     `json:"tokens"`
	CostUSD      float64 `json:"cost_usd"`
	Turns        int     `json:"turns"`
	Unverified   int     `json:"unverified_steps,omitempty"`
	CostMeasured int     `json:"cost_measured_steps,omitempty"`
}

// AggregateExecution folds step entries into one usage. Each entry is counted
// exactly once; the caller must not pass the same step twice.
func AggregateExecution(entries []ExecutionEntry) ExecutionUsage {
	var usage ExecutionUsage
	for _, entry := range entries {
		usage.Turns++
		if entry.EstimatedTokens > 0 {
			usage.Tokens += entry.EstimatedTokens
		} else {
			usage.Unverified++
		}
		if entry.CostMeasured {
			usage.CostUSD += entry.CostUSD
			usage.CostMeasured++
		}
	}
	return usage
}
