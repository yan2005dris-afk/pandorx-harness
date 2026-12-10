package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/seal_receipt"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

var _ seal_receipt.ReceiptSink = (*ReceiptSinkSQLite)(nil)

// ReceiptSinkSQLite implements seal_receipt.ReceiptSink over SQLite.
type ReceiptSinkSQLite struct {
	db *platsqlite.DB
}

// NewReceiptSinkSQLite returns a new ReceiptSinkSQLite instance.
func NewReceiptSinkSQLite(db *platsqlite.DB) *ReceiptSinkSQLite {
	return &ReceiptSinkSQLite{db: db}
}

// DB returns the underlying SQLite DB.
func (s *ReceiptSinkSQLite) DB() *platsqlite.DB {
	return s.db
}

// SaveReceipt persists a sealed receipt into the receipts table.
func (s *ReceiptSinkSQLite) SaveReceipt(ctx context.Context, receipt orchestration.Receipt) error {
	if s.db == nil {
		return fmt.Errorf("receipt_sink: database is not open")
	}
	if receipt.Schema != orchestration.SchemaReceipt {
		return fmt.Errorf("receipt_sink: new writes require schema %q", orchestration.SchemaReceipt)
	}
	if err := receipt.Validate(); err != nil {
		return fmt.Errorf("receipt_sink: %w", err)
	}

	payload, err := json.Marshal(receipt)
	if err != nil {
		return fmt.Errorf("receipt_sink: marshal receipt: %w", err)
	}

	query := `
INSERT INTO receipts (lineage_id, schema, terminal_state, risk_level, payload, created_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(lineage_id) DO UPDATE SET
	schema = excluded.schema,
	terminal_state = excluded.terminal_state,
	risk_level = excluded.risk_level,
	payload = excluded.payload,
	created_at = excluded.created_at;
`
	_, err = s.db.ExecContext(ctx, query,
		receipt.LineageID, receipt.Schema, string(receipt.TerminalState), string(receipt.RiskLevel),
		string(payload), time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("receipt_sink: save receipt: %w", err)
	}
	return nil
}

// GetReceipt retrieves a receipt by its lineage ID. Returns (nil, nil) if not found.
func (s *ReceiptSinkSQLite) GetReceipt(ctx context.Context, lineageID string) (*orchestration.Receipt, error) {
	if s.db == nil {
		return nil, fmt.Errorf("receipt_sink: database is not open")
	}
	if lineageID == "" {
		return nil, fmt.Errorf("receipt_sink: lineage ID is required")
	}

	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT payload FROM receipts WHERE lineage_id = ?;", lineageID).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("receipt_sink: get receipt %q: %w", lineageID, err)
	}

	var r orchestration.Receipt
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return nil, fmt.Errorf("receipt_sink: decode receipt %q: %w", lineageID, err)
	}
	if err := r.Validate(); err != nil {
		return nil, fmt.Errorf("receipt_sink: validate receipt %q: %w", lineageID, err)
	}
	return &r, nil
}
