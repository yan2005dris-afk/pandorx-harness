package sqlite_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	orchsqlite "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/sqlite"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newTestReceiptSink(t *testing.T) (*orchsqlite.ReceiptSinkSQLite, *platsqlite.DB) {
	t.Helper()
	dir := t.TempDir()
	db, err := platsqlite.Open(filepath.Join(dir, "receipts.db"))
	if err != nil {
		t.Fatalf("platsqlite.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return orchsqlite.NewReceiptSinkSQLite(db), db
}

func sampleReceipt(t *testing.T, lineageID string) orchestration.Receipt {
	t.Helper()
	r := orchestration.Receipt{
		Schema:        orchestration.SchemaReceipt,
		LineageID:     lineageID,
		Generation:    1,
		TerminalState: sdomain.StateApproved,
		RiskLevel:     orchestration.RiskLevelLow,
	}
	if err := r.Seal(); err != nil {
		t.Fatalf("Seal: %v", err)
	}
	return r
}

func TestReceiptSinkSaveAndGet(t *testing.T) {
	sink, db := newTestReceiptSink(t)
	ctx := context.Background()

	r := sampleReceipt(t, "lin-100")
	if err := sink.SaveReceipt(ctx, r); err != nil {
		t.Fatalf("SaveReceipt: %v", err)
	}

	got, err := sink.GetReceipt(ctx, "lin-100")
	if err != nil {
		t.Fatalf("GetReceipt: %v", err)
	}
	if got == nil {
		t.Fatal("expected receipt, got nil")
	}
	if got.LineageID != "lin-100" || got.TerminalState != sdomain.StateApproved {
		t.Fatalf("got mismatch: %+v", got)
	}

	// Verify column indexing in relational table
	var terminalState, schema string
	err = db.QueryRowContext(ctx, "SELECT terminal_state, schema FROM receipts WHERE lineage_id = ?;", "lin-100").Scan(&terminalState, &schema)
	if err != nil {
		t.Fatalf("query relational receipts table: %v", err)
	}
	if terminalState != string(sdomain.StateApproved) || schema != orchestration.SchemaReceipt {
		t.Fatalf("relational column mismatch: %s, %s", terminalState, schema)
	}
}

func TestReceiptSinkMissingReturnsNil(t *testing.T) {
	sink, _ := newTestReceiptSink(t)
	got, err := sink.GetReceipt(context.Background(), "non-existent")
	if err != nil {
		t.Fatalf("GetReceipt: %v", err)
	}
	if got != nil {
		t.Fatalf("expected nil, got %+v", got)
	}
}

func TestReceiptSinkReadsLegacyPayloadWithoutRewriting(t *testing.T) {
	sink, db := newTestReceiptSink(t)
	ctx := context.Background()
	legacy := orchestration.Receipt{
		Schema:        "gentle-ai.review-receipt/v1",
		LineageID:     "lin-legacy",
		Generation:    1,
		TerminalState: sdomain.StateApproved,
	}
	payload, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy receipt: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO receipts (lineage_id, schema, terminal_state, risk_level, payload, created_at) VALUES (?, ?, ?, ?, ?, ?);`, legacy.LineageID, legacy.Schema, string(legacy.TerminalState), "", string(payload), "2026-11-24T00:00:00Z"); err != nil {
		t.Fatalf("insert historical receipt: %v", err)
	}

	got, err := sink.GetReceipt(ctx, legacy.LineageID)
	if err != nil {
		t.Fatalf("GetReceipt: %v", err)
	}
	if got == nil || got.Schema != "gentle-ai.review-receipt/v1" {
		t.Fatalf("historical receipt was not preserved: %+v", got)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("Validate historical receipt: %v", err)
	}
	var stored string
	if err := db.QueryRowContext(ctx, "SELECT payload FROM receipts WHERE lineage_id = ?", legacy.LineageID).Scan(&stored); err != nil {
		t.Fatalf("read stored payload: %v", err)
	}
	if stored != string(payload) {
		t.Fatal("reading a historical receipt rewrote its stored payload")
	}
}

func TestReceiptSinkRejectsNewLegacyWrites(t *testing.T) {
	sink, _ := newTestReceiptSink(t)
	legacy := orchestration.Receipt{
		Schema:        "gentle-ai.review-receipt/v1",
		LineageID:     "lin-legacy-new-write",
		Generation:    1,
		TerminalState: sdomain.StateApproved,
	}
	if err := sink.SaveReceipt(context.Background(), legacy); err == nil {
		t.Fatal("SaveReceipt accepted a new write with a historical schema")
	}
}

func TestReceiptSinkReadsNativeAndLegacyReceiptsAfterDatabaseReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "receipts.db")
	db, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open initial database: %v", err)
	}
	sink := orchsqlite.NewReceiptSinkSQLite(db)
	ctx := context.Background()

	native := sampleReceipt(t, "lin-native-reopened")
	if err := sink.SaveReceipt(ctx, native); err != nil {
		t.Fatalf("save native receipt: %v", err)
	}
	legacy := orchestration.Receipt{
		Schema:         "gentle-ai.review-receipt/v1",
		LineageID:      "lin-legacy-reopened",
		Generation:     1,
		TerminalState:  sdomain.StateApproved,
		SelectedLenses: []string{"review-risk"},
	}
	legacyPayload, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy receipt: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO receipts (lineage_id, schema, terminal_state, risk_level, payload, created_at) VALUES (?, ?, ?, ?, ?, ?);`, legacy.LineageID, legacy.Schema, string(legacy.TerminalState), "", string(legacyPayload), "2026-11-24T00:00:00Z"); err != nil {
		t.Fatalf("insert legacy receipt: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close initial database: %v", err)
	}

	reopened, err := platsqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen database: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	reopenedSink := orchsqlite.NewReceiptSinkSQLite(reopened)
	for _, tc := range []struct {
		lineageID  string
		wantSchema string
		wantHash   string
	}{
		{lineageID: native.LineageID, wantSchema: orchestration.SchemaReceipt, wantHash: native.ReceiptHash},
		{lineageID: legacy.LineageID, wantSchema: "gentle-ai.review-receipt/v1"},
	} {
		t.Run(tc.lineageID, func(t *testing.T) {
			got, err := reopenedSink.GetReceipt(ctx, tc.lineageID)
			if err != nil {
				t.Fatalf("GetReceipt after reopen: %v", err)
			}
			if got == nil || got.Schema != tc.wantSchema {
				t.Fatalf("receipt after reopen = %+v, want schema %q", got, tc.wantSchema)
			}
			if tc.wantHash != "" && got.ReceiptHash != tc.wantHash {
				t.Fatalf("receipt hash = %q, want %q", got.ReceiptHash, tc.wantHash)
			}
		})
	}
}
