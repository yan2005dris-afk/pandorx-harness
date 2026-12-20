package runner

import (
	"fmt"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/runner/lineage"
)

type SealReceiptService struct{}

func NewSealReceiptService() *SealReceiptService { return &SealReceiptService{} }

type SealReceiptRequest struct {
	Receipt orchestration.Receipt
}

type SealReceiptResult struct {
	Identity string
}

func (s *SealReceiptService) Run(req SealReceiptRequest) (*SealReceiptResult, error) {
	if req.Receipt.LineageID == "" {
		return nil, fmt.Errorf("seal_receipt: lineage_id required")
	}
	if err := req.Receipt.Validate(); err != nil {
		return nil, fmt.Errorf("seal_receipt: %w", err)
	}
	return &SealReceiptResult{Identity: req.Receipt.LineageID}, nil
}
