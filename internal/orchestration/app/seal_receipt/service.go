// Package seal_receipt validates a Receipt built outside of run_flow. v0.1
// simply runs the Pandorx Receipt.Validate() check; in v0.2
// this facade will also recompute hashes for tampered entries.
package seal_receipt

import (
	"fmt"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

type Service struct{}

func NewService() *Service { return &Service{} }

type Request struct {
	Receipt orchestration.Receipt
}

type Result struct {
	Identity string
}

func (s *Service) Run(req Request) (*Result, error) {
	if req.Receipt.LineageID == "" {
		return nil, fmt.Errorf("seal_receipt: lineage_id required")
	}
	if err := req.Receipt.Validate(); err != nil {
		return nil, fmt.Errorf("seal_receipt: %w", err)
	}
	return &Result{Identity: req.Receipt.LineageID}, nil
}
