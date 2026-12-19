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
// read as zero (D2/D3). Turns count sealed steps.
type ExecutionUsage struct {
	Tokens     int
	CostUSD    float64
	Turns      int
	Unverified int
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
		}
	}
	return usage
}
