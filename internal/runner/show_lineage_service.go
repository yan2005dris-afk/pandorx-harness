package runner

import (
	"context"
	"fmt"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

type ShowLineageService struct{}

func NewShowLineageService() *ShowLineageService { return &ShowLineageService{} }

type ShowLineageRequest struct {
	LineageID string
	Sink      LineageSink
}

type ShowLineageResult struct {
	Lineage *orchestration.Lineage
}

func (s *ShowLineageService) Run(ctx context.Context, req ShowLineageRequest) (*ShowLineageResult, error) {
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
	return &ShowLineageResult{Lineage: l}, nil
}
