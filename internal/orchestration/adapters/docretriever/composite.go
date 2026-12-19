// Package docretriever composes the project knowledge into the Planner's
// context: it wraps the existing run_flow.ContextRetriever (RAG) and appends
// the tiered knowledge block — cached official documentation, and the
// community findings that answer diagnostic questions.
package docretriever

import (
	"context"
	"fmt"
	"strings"

	contextmgmt "github.com/yan2005dris-afk/pandorx/internal/context_mgmt/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/doccache"
)

// CompositeContextRetriever embeds a retriever and the local knowledge
// services. It does not change the run_flow port: the wrapped retriever is
// returned untouched for the RAG part, and the knowledge block follows when
// it adds value.
type CompositeContextRetriever struct {
	rag    run_flow.ContextRetriever
	docs   *doccache.Service
	tiered *doccache.TieredService
	// knowledgeBudget is the knowledge.total cap; zero means the default.
	knowledgeBudget int
	counter         *contextmgmt.HeuristicCounter
}

// Compile-time port satisfaction.
var _ run_flow.ContextRetriever = (*CompositeContextRetriever)(nil)

// New wires the composite retriever. Either dependency may be nil; a nil
// docs service only returns rag results.
func New(rag run_flow.ContextRetriever, docs *doccache.Service) *CompositeContextRetriever {
	return &CompositeContextRetriever{rag: rag, docs: docs, counter: contextmgmt.NewHeuristicCounter()}
}

// WithTiered attaches the three-level cascade (S5). When set, the cascade
// owns the knowledge block — it already serves cached official docs at its
// local level — and the plain docs path is only its fallback.
func (c *CompositeContextRetriever) WithTiered(tiered *doccache.TieredService) *CompositeContextRetriever {
	c.tiered = tiered
	return c
}

// WithKnowledgeBudget sets the knowledge.total cap from the budget plan.
func (c *CompositeContextRetriever) WithKnowledgeBudget(limit int) *CompositeContextRetriever {
	c.knowledgeBudget = limit
	return c
}

// RetrieveContext returns the RAG context plus the capped knowledge block.
// Knowledge failures never fail the prompt.
func (c *CompositeContextRetriever) RetrieveContext(ctx context.Context, query string) (string, error) {
	limit := c.knowledgeBudget
	if limit <= 0 {
		limit = run_flow.KnowledgeTotalBudgetTokens
	}
	text, _, err := c.RetrieveContextWithUsage(ctx, query, limit)
	return text, err
}

// RetrieveContextWithUsage applies the cap and reports kept tokens, whether it
// truncated and how many it left out. The marker is visible: never silent.
func (c *CompositeContextRetriever) RetrieveContextWithUsage(ctx context.Context, query string, limit int) (string, run_flow.ContextBudgetUsage, error) {
	var ragText string
	if c.rag != nil {
		text, err := c.rag.RetrieveContext(ctx, query)
		if err != nil {
			return "", run_flow.ContextBudgetUsage{}, fmt.Errorf("docretriever: rag: %w", err)
		}
		ragText = text
	}

	kept, truncated, dropped, marker := truncateKnowledge(c.knowledgeText(ctx, query), limit, c.counter)
	usage := run_flow.ContextBudgetUsage{ID: run_flow.BudgetKnowledgeTotal, Limit: limit, Used: c.counter.CountTokens(kept), Truncated: truncated, DroppedTokens: dropped, Marker: marker}
	return joinKnowledge(ragText, kept), usage, nil
}

// knowledgeText collects the tiered or plain-cache knowledge block.
func (c *CompositeContextRetriever) knowledgeText(ctx context.Context, query string) string {
	if c.tiered != nil {
		return c.tiered.Retrieve(ctx, query, false).Content
	}
	if c.docs == nil {
		return ""
	}
	techs, err := c.docs.TechsForQuery(ctx, query)
	if err != nil || len(techs) == 0 {
		return ""
	}
	docsBlock, _ := c.docs.GetTechContext(ctx, techs)
	return docsBlock
}

// truncateKnowledge keeps whole sections while they fit with the marker.
func truncateKnowledge(text string, limit int, counter *contextmgmt.HeuristicCounter) (string, bool, int, string) {
	text = strings.TrimSpace(text)
	if text == "" || limit <= 0 {
		return "", false, 0, ""
	}
	total := counter.CountTokens(text)
	if total <= limit {
		return text, false, 0, ""
	}
	kept := ""
	for _, section := range knowledgeSections(text) {
		next := strings.TrimSpace(kept + "\n\n" + section)
		dropped := total - counter.CountTokens(next)
		if counter.CountTokens(next+knowledgeTruncationMarker(dropped)) > limit {
			break
		}
		kept = next
	}
	dropped := total - counter.CountTokens(kept)
	marker := knowledgeTruncationMarker(dropped)
	if counter.CountTokens(kept+marker) > limit {
		return "", true, total, ""
	}
	return kept + marker, true, dropped, marker
}

// knowledgeSections splits on "## " (a docs block) and "### " (a finding).
func knowledgeSections(text string) []string {
	var sections []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "### ") || len(sections) == 0 {
			sections = append(sections, line)
			continue
		}
		sections[len(sections)-1] += "\n" + line
	}
	return sections
}

// knowledgeTruncationMarker is the visible record of the cap.
func knowledgeTruncationMarker(dropped int) string {
	return fmt.Sprintf("\n\n[technical knowledge truncated: %d tokens omitted]", dropped)
}

// joinKnowledge appends the knowledge block to the RAG text, keeping one
// separator newline and skipping an empty side.
func joinKnowledge(ragText, knowledge string) string {
	ragText = strings.TrimRight(ragText, "\n")
	knowledge = strings.TrimSpace(knowledge)
	switch {
	case ragText == "":
		return knowledge
	case knowledge == "":
		return ragText
	default:
		return ragText + "\n" + knowledge
	}
}
