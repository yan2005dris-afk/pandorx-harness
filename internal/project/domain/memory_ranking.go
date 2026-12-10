package domain

// MemoryRankingWeights is the fixed additive score recipe from the approved
// memory lifecycle plan, tuned against the local read-only retrieval benchmark.
const (
	MemoryRankingRelevanceWeight  = 0.80
	MemoryRankingImportanceWeight = 0.10
	MemoryRankingRecencyWeight    = 0.05
	MemoryRankingUsageWeight      = 0.05
)

type MemoryRankingPolicy struct {
	DefaultImportance float64
	HalfLifeDays      float64
}

func RankingPolicyForCategory(category Category) MemoryRankingPolicy {
	switch category {
	case CategoryDecision:
		return MemoryRankingPolicy{DefaultImportance: 0.8, HalfLifeDays: 365}
	case CategoryConstraint:
		return MemoryRankingPolicy{DefaultImportance: 0.9, HalfLifeDays: 730}
	case CategoryConvention:
		return MemoryRankingPolicy{DefaultImportance: 0.7, HalfLifeDays: 365}
	case CategoryGotcha:
		return MemoryRankingPolicy{DefaultImportance: 0.7, HalfLifeDays: 180}
	case CategoryProposal:
		return MemoryRankingPolicy{DefaultImportance: 0.4, HalfLifeDays: 60}
	case CategoryHistory:
		return MemoryRankingPolicy{DefaultImportance: 0.3, HalfLifeDays: 30}
	case CategoryGitProfile:
		// Git identity, remote and branch rules constrain repository work.
		return MemoryRankingPolicy{DefaultImportance: 0.9, HalfLifeDays: 730}
	default:
		return MemoryRankingPolicy{DefaultImportance: 0.4, HalfLifeDays: 30}
	}
}

// RankingStateFactor returns the approved lifecycle multiplier. Empty state
// means approved for records predating lifecycle metadata.
func RankingStateFactor(state MemoryState) float64 {
	switch state {
	case "", MemoryStateApproved:
		return 1
	case MemoryStateProposed:
		return 0.5
	case MemoryStateDeprecated:
		return 0.25
	default:
		return 0
	}
}
