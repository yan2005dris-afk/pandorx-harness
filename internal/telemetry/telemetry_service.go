package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
	"github.com/yan2005dris-afk/pandorx/internal/sqlite"
)

// Aggregation contains summarized token and cost usage.
type Aggregation struct {
	TokensIn               int     `json:"tokens_in"`
	TokensInMeasuredCount  int     `json:"tokens_in_measured_count"`
	TokensOut              int     `json:"tokens_out"`
	TokensOutMeasuredCount int     `json:"tokens_out_measured_count"`
	TotalTokens            int     `json:"total_tokens"`
	CostUSD                float64 `json:"cost_usd"`
	CostMeasuredCount      int     `json:"cost_measured_count"`
	Count                  int     `json:"count"`
}

// TelemetryReport holds the complete telemetry summary broken down by provider, role/kind, and lens.
type TelemetryReport struct {
	Total      Aggregation            `json:"total"`
	ByProvider map[string]Aggregation `json:"by_provider"`
	ByKind     map[string]Aggregation `json:"by_kind"`
	ByLens     map[string]Aggregation `json:"by_lens"`
	LineageID  string                 `json:"lineage_id,omitempty"`
	// Orchestrator holds the dedicated aggregation of orchestrator step costs.
	// It is a convenience field so consumers can read the orchestrator cost
	// without iterating ByKind.
	Orchestrator Aggregation `json:"orchestrator,omitempty"`
	// Skipped counts step records whose payload could not be decoded. They are
	// excluded from every total, so a non-zero value means the totals are a
	// lower bound.
	Skipped int `json:"skipped,omitempty"`
}

// TelemetryService queries SQLite `step_records` to report telemetry.
type TelemetryService struct {
	db *sqlite.DB
}

// NewTelemetryService creates a new telemetry query service.
func NewTelemetryService(db *sqlite.DB) *TelemetryService {
	return &TelemetryService{db: db}
}

// QueryReport aggregates telemetry from `step_records` for a given lineage or across all records.
func (s *TelemetryService) QueryReport(ctx context.Context, lineageID string) (*TelemetryReport, error) {
	if s.db == nil {
		return nil, fmt.Errorf("telemetry: database is not open")
	}

	query := `SELECT kind, lens, provider, payload FROM step_records`
	var args []any
	if lineageID != "" {
		query += ` WHERE lineage_id = ?`
		args = append(args, lineageID)
	}
	query += ` ORDER BY sequence ASC;`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("telemetry: query step_records: %w", err)
	}
	defer rows.Close()

	report := &TelemetryReport{
		ByProvider: make(map[string]Aggregation),
		ByKind:     make(map[string]Aggregation),
		ByLens:     make(map[string]Aggregation),
		LineageID:  lineageID,
	}

	for rows.Next() {
		var kind, lens, provider, rawPayload string
		if err := rows.Scan(&kind, &lens, &provider, &rawPayload); err != nil {
			return nil, fmt.Errorf("telemetry: scan step record: %w", err)
		}

		var record orchestration.StepRecord
		if err := json.Unmarshal([]byte(rawPayload), &record); err != nil {
			report.Skipped++
			continue
		}

		tin := record.TokensIn
		tout := record.TokensOut
		cost := record.CostUSD
		tinMeasured := record.TokensInMeasured
		toutMeasured := record.TokensOutMeasured
		costMeasured := record.CostMeasured

		addUsage(&report.Total, tin, tout, cost, tinMeasured, toutMeasured, costMeasured)

		provKey := provider
		if provKey == "" {
			provKey = "unknown"
		}
		pAgg := report.ByProvider[provKey]
		addUsage(&pAgg, tin, tout, cost, tinMeasured, toutMeasured, costMeasured)
		report.ByProvider[provKey] = pAgg

		kindKey := kind
		if kindKey == "" {
			kindKey = "unknown"
		}
		kAgg := report.ByKind[kindKey]
		addUsage(&kAgg, tin, tout, cost, tinMeasured, toutMeasured, costMeasured)
		report.ByKind[kindKey] = kAgg

		if kind == "orchestrator" {
			addUsage(&report.Orchestrator, tin, tout, cost, tinMeasured, toutMeasured, costMeasured)
		}

		if lens != "" {
			lAgg := report.ByLens[lens]
			addUsage(&lAgg, tin, tout, cost, tinMeasured, toutMeasured, costMeasured)
			report.ByLens[lens] = lAgg
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("telemetry: iterate step_records: %w", err)
	}

	return report, nil
}

func addUsage(a *Aggregation, tin, tout int, cost float64, tinMeasured, toutMeasured, costMeasured *bool) {
	// Legacy non-zero values remain included. Legacy zeros cannot be known to
	// have been measured, while explicit true flags make measured zero visible.
	if metricMeasured(tinMeasured, tin) {
		a.TokensIn += tin
		a.TokensInMeasuredCount++
	}
	if metricMeasured(toutMeasured, tout) {
		a.TokensOut += tout
		a.TokensOutMeasuredCount++
	}
	if metricMeasuredCost(costMeasured, cost) {
		a.CostUSD += cost
		a.CostMeasuredCount++
	}
	if metricMeasured(tinMeasured, tin) {
		a.TotalTokens += tin
	}
	if metricMeasured(toutMeasured, tout) {
		a.TotalTokens += tout
	}
	a.Count++
}

func metricMeasured(flag *bool, value int) bool {
	if flag != nil {
		return *flag
	}
	return value != 0
}

func metricMeasuredCost(flag *bool, value float64) bool {
	if flag != nil {
		return *flag
	}
	return value != 0
}

// FormatPlainText formats a Report as a human-readable table/summary.
func FormatPlainText(r *TelemetryReport) string {
	if r == nil {
		return "No telemetry data available.\n"
	}

	title := "Telemetry Summary (All Lineages)"
	if r.LineageID != "" {
		title = fmt.Sprintf("Telemetry Summary for Lineage %s", r.LineageID)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "=== %s ===\n", title)
	fmt.Fprintf(&b, "Total Tokens In:  %d (%d measured)\n", r.Total.TokensIn, r.Total.TokensInMeasuredCount)
	fmt.Fprintf(&b, "Total Tokens Out: %d (%d measured)\n", r.Total.TokensOut, r.Total.TokensOutMeasuredCount)
	fmt.Fprintf(&b, "Total Tokens:     %d\n", r.Total.TotalTokens)
	fmt.Fprintf(&b, "Total Cost (USD): $%.6f (%d measured)\n", r.Total.CostUSD, r.Total.CostMeasuredCount)
	fmt.Fprintf(&b, "Total Steps:      %d\n", r.Total.Count)
	if r.Skipped > 0 {
		fmt.Fprintf(&b, "WARNING: %d step record(s) could not be decoded and are excluded from the totals.\n", r.Skipped)
	}
	b.WriteString("\n")

	// Orchestrator cost breakdown — always shown when there is data.
	if r.Orchestrator.Count > 0 {
		agg := r.Orchestrator
		fmt.Fprintf(&b, "--- Orchestrator Cost Breakdown ---\n")
		fmt.Fprintf(&b, "  Tokens In:  %d (%d measured)\n", agg.TokensIn, agg.TokensInMeasuredCount)
		fmt.Fprintf(&b, "  Tokens Out: %d (%d measured)\n", agg.TokensOut, agg.TokensOutMeasuredCount)
		fmt.Fprintf(&b, "  Total Tokens: %d\n", agg.TotalTokens)
		fmt.Fprintf(&b, "  Cost (USD): $%.6f (%d measured)\n", agg.CostUSD, agg.CostMeasuredCount)
		fmt.Fprintf(&b, "  Steps: %d\n", agg.Count)
		b.WriteString("\n")
	}

	writeSection(&b, "By Provider", 14, r.ByProvider)
	writeSection(&b, "By Role / Step Kind", 14, r.ByKind)
	writeSection(&b, "By Review Lens", 24, r.ByLens)
	return b.String()
}

func writeSection(b *strings.Builder, title string, width int, m map[string]Aggregation) {
	if len(m) == 0 {
		return
	}
	fmt.Fprintf(b, "--- %s ---\n", title)
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		agg := m[k]
		fmt.Fprintf(b, "  %-*s %7d in / %6d out / %7d total | $%.6f (%d steps; measured in/out/cost %d/%d/%d)\n",
			width, k+":", agg.TokensIn, agg.TokensOut, agg.TotalTokens, agg.CostUSD, agg.Count,
			agg.TokensInMeasuredCount, agg.TokensOutMeasuredCount, agg.CostMeasuredCount)
	}
	b.WriteString("\n")
}
