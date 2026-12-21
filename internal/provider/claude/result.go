package claude

import (
	"github.com/yan2005dris-afk/pandorx/internal/provider"
	"github.com/yan2005dris-afk/pandorx/internal/provider/textutil"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

// resultMetrics is the part of the JSON result envelope the adapter projects:
// the final text, usage and cost. It arrives whole in --output-format json and
// as the last event of stream-json, so both modes project it the same way.
type resultMetrics struct {
	Result      *string  `json:"result"`
	TotalCostUS *float64 `json:"total_cost_usd"`
	Usage       struct {
		InputTokens              *int `json:"input_tokens"`
		CacheCreationInputTokens *int `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     *int `json:"cache_read_input_tokens"`
		OutputTokens             *int `json:"output_tokens"`
	} `json:"usage"`
}

// resultEnvelope is one JSON object of the output: the metrics behind the type.
type resultEnvelope struct {
	Type string `json:"type"`
	resultMetrics
}

// projectResult turns a result envelope into the provider response, the same
// projection in the streaming and the batch paths.
func projectResult(req provider.ProviderRequest, sessionID string, resumed bool, durationMs int64, metrics resultMetrics) provider.ProviderResponse {
	inTokens, outTokens, cost := 0, 0, 0.0
	measuredIn, measuredOut, measuredCost := false, false, false
	if metrics.Usage.InputTokens != nil {
		inTokens, measuredIn = *metrics.Usage.InputTokens, true
	}
	if metrics.Usage.CacheCreationInputTokens != nil {
		inTokens += *metrics.Usage.CacheCreationInputTokens
		measuredIn = true
	}
	if metrics.Usage.CacheReadInputTokens != nil {
		inTokens += *metrics.Usage.CacheReadInputTokens
		measuredIn = true
	}
	if metrics.Usage.OutputTokens != nil {
		outTokens, measuredOut = *metrics.Usage.OutputTokens, true
	}
	if metrics.TotalCostUS != nil {
		cost, measuredCost = *metrics.TotalCostUS, true
	}

	output := ""
	if metrics.Result != nil {
		output = *metrics.Result
	}
	findings, findingsParseError := parseFindings(req, output)
	return provider.ProviderResponse{
		Output:             output,
		TokensIn:           inTokens,
		TokensOut:          outTokens,
		CostUSD:            cost,
		TokensInMeasured:   ptr(measuredIn),
		TokensOutMeasured:  ptr(measuredOut),
		CostMeasured:       ptr(measuredCost),
		Findings:           findings,
		FindingsParseError: findingsParseError,
		DurationMs:         durationMs,
		SessionID:          sessionID,
		SessionResumed:     resumed,
	}
}

// parseFindings reads the lens findings out of an answer; no lens asks none.
func parseFindings(req provider.ProviderRequest, answer string) ([]orchestration.Finding, string) {
	var findings []orchestration.Finding
	var parseError string
	if len(req.Lenses) > 0 {
		parsed, err := textutil.ParseFindingsForLenses(req.Lenses, answer)
		if err != nil {
			parseError = err.Error()
		} else {
			findings = parsed
		}
	} else if req.Lens != "" {
		parsed, err := textutil.ParseFindings(req.Lens, answer)
		if err != nil {
			parseError = err.Error()
		} else {
			findings = parsed
		}
	}
	return findings, parseError
}
