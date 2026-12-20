package memory

import (
	"github.com/yan2005dris-afk/pandorx/internal/project"
)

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

func RankingPolicyForCategory(category project.Category) MemoryRankingPolicy {
	switch category {
	case project.CategoryDecision:
		return MemoryRankingPolicy{DefaultImportance: 0.8, HalfLifeDays: 365}
	case project.CategoryConstraint:
		return MemoryRankingPolicy{DefaultImportance: 0.9, HalfLifeDays: 730}
	case project.CategoryConvention:
		return MemoryRankingPolicy{DefaultImportance: 0.7, HalfLifeDays: 365}
	case project.CategoryGotcha:
		return MemoryRankingPolicy{DefaultImportance: 0.7, HalfLifeDays: 180}
	case project.CategoryProposal:
		return MemoryRankingPolicy{DefaultImportance: 0.4, HalfLifeDays: 60}
	case project.CategoryHistory:
		return MemoryRankingPolicy{DefaultImportance: 0.3, HalfLifeDays: 30}
	case project.CategoryGitProfile:
		// Git identity, remote and branch rules constrain repository work.
		return MemoryRankingPolicy{DefaultImportance: 0.9, HalfLifeDays: 730}
	default:
		return MemoryRankingPolicy{DefaultImportance: 0.4, HalfLifeDays: 30}
	}
}

// RankingStateFactor returns the approved lifecycle multiplier. Empty state
// means approved for records predating lifecycle metadata.
func RankingStateFactor(state project.MemoryState) float64 {
	switch state {
	case "", project.MemoryStateApproved:
		return 1
	case project.MemoryStateProposed:
		return 0.5
	case project.MemoryStateDeprecated:
		return 0.25
	default:
		return 0
	}
}
