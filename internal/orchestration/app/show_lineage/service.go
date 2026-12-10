// Package show_lineage is the facade for the "render a lineage for
// inspection" use case. v0.1 stub: reads the lineage from the Sink and
// returns it; the rich renderer (TUI/text/JSON) lands in a follow-up.
package show_lineage

import (
	"context"
	"fmt"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

type Service struct{}

func NewService() *Service { return &Service{} }

type Request struct {
	LineageID string
	Sink      run_flow.LineageSink
}

type Result struct {
	Lineage *orchestration.Lineage
}

func (s *Service) Run(ctx context.Context, req Request) (*Result, error) {
	if req.LineageID == "" {
		return nil, fmt.Errorf("show_lineage: LineageID is required")
	}
	if req.Sink == nil {
		return nil, fmt.Errorf("show_lineage: Sink is required")
	}
	l, err := req.Sink.Load(ctx, req.LineageID)
	if err != nil {
		return nil, fmt.Errorf("show_lineage: %w", err)
	}
	return &Result{Lineage: l}, nil
}
