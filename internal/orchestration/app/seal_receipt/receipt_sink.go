package seal_receipt

import (
	"context"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// ReceiptSink is the outbound port for persisting terminal receipts.
type ReceiptSink interface {
	SaveReceipt(ctx context.Context, receipt orchestration.Receipt) error
	GetReceipt(ctx context.Context, lineageID string) (*orchestration.Receipt, error)
}
