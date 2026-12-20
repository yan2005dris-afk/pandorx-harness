package cli

import (
	"context"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/memory"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
)

type delegationRecallService interface {
	Recall(context.Context, string, int, memory.Options) (memory.RecallResult, error)
	RecordUsed(context.Context, []memory.Used) error
}

// delegationContextRetriever applies approved-memory Recall and keeps lineage
// search as a separate context source, since lineage records have no approval state.
type delegationContextRetriever struct {
	recall   delegationRecallService
	lineages run_flow.ContextRetriever
}

var _ run_flow.ContextRetriever = (*delegationContextRetriever)(nil)
var _ run_flow.RecallContextProvider = (*delegationContextRetriever)(nil)

func (r *delegationContextRetriever) RecallContext(ctx context.Context, query string, budgetTokens int) (run_flow.RecallContextResult, error) {
	result, err := r.recall.Recall(ctx, query, budgetTokens, memory.Options{})
	if err != nil {
		return run_flow.RecallContextResult{}, err
	}
	parts := make([]string, 0, 2)
	if text := strings.TrimSpace(result.Context); text != "" {
		parts = append(parts, "## Memoria aprobada del proyecto\n"+text)
	}
	if r.lineages != nil {
		text, lineageErr := r.lineages.RetrieveContext(ctx, query)
		if lineageErr == nil && strings.TrimSpace(text) != "" {
			parts = append(parts, "## Historial de ejecuciones\n"+strings.TrimSpace(text))
		}
	}
	return run_flow.RecallContextResult{
		Context: strings.Join(parts, "\n\n"),
		Used:    toRunFlowRecalled(result.Used),
		Notice:  result.Notice,
	}, nil
}

func (r *delegationContextRetriever) RetrieveContext(ctx context.Context, query string) (string, error) {
	result, err := r.RecallContext(ctx, query, run_flow.DefaultRecallTokenBudget)
	if err != nil {
		return "", err
	}
	if result.Notice != "" {
		if result.Context != "" {
			result.Context += "\n\n"
		}
		result.Context += "## Aviso de memoria\n" + result.Notice
	}
	return result.Context, nil
}

func (r *delegationContextRetriever) RecordUsed(ctx context.Context, used []run_flow.RecalledMemory) error {
	items := make([]memory.Used, 0, len(used))
	for _, item := range used {
		items = append(items, memory.Used{ID: item.ID, Score: item.Score})
	}
	return r.recall.RecordUsed(ctx, items)
}

func toRunFlowRecalled(used []memory.Used) []run_flow.RecalledMemory {
	items := make([]run_flow.RecalledMemory, 0, len(used))
	for _, item := range used {
		items = append(items, run_flow.RecalledMemory{ID: item.ID, Score: item.Score})
	}
	return items
}
