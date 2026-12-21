package verifier

import (
	"fmt"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// Thresholds defines static code quality limits.
type Thresholds struct {
	CyclomaticWarn  int `json:"cyclomatic_warn"`
	CyclomaticBlock int `json:"cyclomatic_block"`
	CognitiveWarn   int `json:"cognitive_warn"`
	CognitiveBlock  int `json:"cognitive_block"`
	LOCWarn         int `json:"loc_warn"`
	LOCBlock        int `json:"loc_block"`
	NestingWarn     int `json:"nesting_warn"`
	NestingBlock    int `json:"nesting_block"`
}

// DefaultThresholds returns the recommended Pandorx complexity thresholds.
func DefaultThresholds() Thresholds {
	return Thresholds{
		CyclomaticWarn:  10,
		CyclomaticBlock: 15,
		CognitiveWarn:   12,
		CognitiveBlock:  15,
		LOCWarn:         40,
		LOCBlock:        60,
		NestingWarn:     3,
		NestingBlock:    4,
	}
}

// EvaluateComplexity evaluates a function's metrics against given thresholds and produces
// Findings attributed to LensComplexityClarity.
func EvaluateComplexity(m FuncMetrics, th Thresholds) []orchestration.Finding {
	locStr := fmt.Sprintf("%s:%d", m.Filename, m.Line)
	var findings []orchestration.Finding

	checkMetric := func(val, warn, block int, metricName, proofRef string) {
		if val >= block {
			findings = append(findings, orchestration.Finding{
				Lens:      orchestration.LensComplexityClarity,
				Location:  locStr,
				Severity:  orchestration.SeverityMajor,
				Claim:     fmt.Sprintf("Function %s has %s %d (blocking limit %d)", m.Name, metricName, val, block),
				Evidence:  fmt.Sprintf("%s: %d >= %d", metricName, val, block),
				ProofRefs: []string{proofRef},
			})
		} else if val >= warn {
			findings = append(findings, orchestration.Finding{
				Lens:      orchestration.LensComplexityClarity,
				Location:  locStr,
				Severity:  orchestration.SeverityMinor,
				Claim:     fmt.Sprintf("Function %s has elevated %s %d (warning limit %d)", m.Name, metricName, val, warn),
				Evidence:  fmt.Sprintf("%s: %d >= %d", metricName, val, warn),
				ProofRefs: []string{proofRef},
			})
		}
	}

	checkMetric(m.Cyclomatic, th.CyclomaticWarn, th.CyclomaticBlock, "cyclomatic complexity", "complexity-cyclomatic")
	checkMetric(m.Cognitive, th.CognitiveWarn, th.CognitiveBlock, "cognitive complexity", "complexity-cognitive")
	checkMetric(m.LOC, th.LOCWarn, th.LOCBlock, "lines of code", "complexity-loc")
	checkMetric(m.MaxNesting, th.NestingWarn, th.NestingBlock, "max nesting depth", "complexity-nesting")

	return findings
}
