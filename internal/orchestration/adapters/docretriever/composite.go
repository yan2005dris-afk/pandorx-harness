// Package docretriever composes the project knowledge into the Planner's
// context: it wraps the existing run_flow.ContextRetriever (RAG) and appends
// the tiered knowledge block — cached official documentation, and the
// community findings that answer diagnostic questions.
package docretriever

import (
	"context"
	"fmt"
	"strings"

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
}

// Compile-time port satisfaction.
var _ run_flow.ContextRetriever = (*CompositeContextRetriever)(nil)

// New wires the composite retriever. Either dependency may be nil; a nil
// docs service only returns rag results.
func New(rag run_flow.ContextRetriever, docs *doccache.Service) *CompositeContextRetriever {
	return &CompositeContextRetriever{rag: rag, docs: docs}
}

// WithTiered attaches the three-level cascade (S5). When set, the cascade
// owns the knowledge block — it already serves cached official docs at its
// local level — and the plain docs path is only its fallback.
func (c *CompositeContextRetriever) WithTiered(tiered *doccache.TieredService) *CompositeContextRetriever {
	c.tiered = tiered
	return c
}

// RetrieveContext returns the RAG-retrieved context with the tiered
// knowledge block appended. Knowledge failures are tolerated: the RAG
// result is returned as-is, because a prompt must never fail because the
// web was unreachable.
func (c *CompositeContextRetriever) RetrieveContext(ctx context.Context, query string) (string, error) {
	var ragText string
	if c.rag != nil {
		text, err := c.rag.RetrieveContext(ctx, query)
		if err != nil {
			return "", fmt.Errorf("docretriever: rag: %w", err)
		}
		ragText = text
	}

	if c.tiered != nil {
		result := c.tiered.Retrieve(ctx, query, false)
		return joinKnowledge(ragText, result.Content), nil
	}

	if c.docs == nil {
		return ragText, nil
	}

	techs, err := c.docs.TechsForQuery(ctx, query)
	if err != nil || len(techs) == 0 {
		return ragText, nil
	}

	docsBlock, err := c.docs.GetTechContext(ctx, techs)
	if err != nil || strings.TrimSpace(docsBlock) == "" {
		return ragText, nil
	}
	return joinKnowledge(ragText, docsBlock), nil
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
