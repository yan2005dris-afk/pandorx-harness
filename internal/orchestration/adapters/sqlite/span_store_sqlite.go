package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/trace"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// SpanStoreSQLite persists Phoenix-style agent spans in the workspace SQLite database.
type SpanStoreSQLite struct {
	db *platformsqlite.DB
}

var _ trace.SpanStore = (*SpanStoreSQLite)(nil)
var _ trace.SpanPruner = (*SpanStoreSQLite)(nil)

// NewSpanStoreSQLite creates a SpanStore backed by the workspace SQLite engine.
func NewSpanStoreSQLite(db *platformsqlite.DB) *SpanStoreSQLite {
	return &SpanStoreSQLite{db: db}
}

// RecordSpan normalizes, sanitizes, and inserts one span into agent_spans.
func (s *SpanStoreSQLite) RecordSpan(ctx context.Context, span trace.AgentSpan) (trace.AgentSpan, error) {
	if s == nil || s.db == nil {
		return trace.AgentSpan{}, fmt.Errorf("span store: sqlite db is nil")
	}
	norm, err := trace.NormalizeSpan(span)
	if err != nil {
		return trace.AgentSpan{}, err
	}
	truncInt := 0
	if norm.Truncated {
		truncInt = 1
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO agent_spans (
			trace_id, span_id, parent_span_id, span_kind, name, status, summary,
			input_text, output_text, input_hash, output_hash, truncated,
			attributes_json, started_at, ended_at, duration_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		norm.TraceID, norm.SpanID, norm.ParentSpanID, string(norm.SpanKind),
		norm.Name, string(norm.Status), norm.Summary,
		norm.InputText, norm.OutputText, norm.InputHash, norm.OutputHash, truncInt,
		norm.AttributesJSON, norm.StartedAt.UTC(), norm.EndedAt, norm.DurationMS,
	)
	if err != nil {
		return trace.AgentSpan{}, fmt.Errorf("span store: insert span %q: %w", norm.SpanID, err)
	}
	if seq, err := res.LastInsertId(); err == nil {
		norm.Seq = seq
	}
	return norm, nil
}

// ListSpansByTrace returns all spans for a trace ordered by insertion sequence.
func (s *SpanStoreSQLite) ListSpansByTrace(ctx context.Context, traceID string) ([]trace.AgentSpan, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("span store: sqlite db is nil")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT seq, trace_id, span_id, parent_span_id, span_kind, name, status, summary,
		       input_text, output_text, input_hash, output_hash, truncated,
		       attributes_json, started_at, ended_at, duration_ms
		FROM agent_spans
		WHERE trace_id = ?
		ORDER BY seq ASC`, traceID)
	if err != nil {
		return nil, fmt.Errorf("span store: list trace %q: %w", traceID, err)
	}
	defer rows.Close()

	out := []trace.AgentSpan{}
	for rows.Next() {
		var sp trace.AgentSpan
		var kind, status string
		var trunc int
		var ended sql.NullTime
		if err := rows.Scan(
			&sp.Seq, &sp.TraceID, &sp.SpanID, &sp.ParentSpanID, &kind, &sp.Name, &status, &sp.Summary,
			&sp.InputText, &sp.OutputText, &sp.InputHash, &sp.OutputHash, &trunc,
			&sp.AttributesJSON, &sp.StartedAt, &ended, &sp.DurationMS,
		); err != nil {
			return nil, fmt.Errorf("span store: scan span: %w", err)
		}
		sp.SpanKind = trace.SpanKind(kind)
		sp.Status = trace.SpanStatus(status)
		sp.Truncated = trunc != 0
		if ended.Valid {
			t := ended.Time
			sp.EndedAt = &t
		}
		out = append(out, sp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("span store: iterate spans: %w", err)
	}
	return out, nil
}

// pruneSpanPredicate selects spans recorded before the cutoff. Both stored
// time formats are UTC text, so the first 19 characters are compared.
const pruneSpanPredicate = `substr(started_at, 1, 19) < ?`

// PruneSpans reports (dry run) or deletes spans started before the cutoff. A
// span is one row with no dependent rows, so the cutoff is the whole rule and
// the operation is idempotent.
func (s *SpanStoreSQLite) PruneSpans(ctx context.Context, before time.Time, apply bool) (trace.PruneReport, error) {
	if s == nil || s.db == nil {
		return trace.PruneReport{}, fmt.Errorf("span store: sqlite db is nil")
	}
	cutoff := before.UTC().Format("2006-01-02 15:04:05")
	report := trace.PruneReport{Before: before.UTC(), Applied: apply}
	if !apply {
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_spans WHERE `+pruneSpanPredicate, cutoff).Scan(&report.Spans); err != nil {
			return trace.PruneReport{}, fmt.Errorf("span store: count prunable spans: %w", err)
		}
		return report, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return trace.PruneReport{}, fmt.Errorf("span store: begin prune: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM agent_spans WHERE `+pruneSpanPredicate, cutoff)
	if err != nil {
		return trace.PruneReport{}, fmt.Errorf("span store: prune spans: %w", err)
	}
	if report.Spans, err = res.RowsAffected(); err != nil {
		return trace.PruneReport{}, fmt.Errorf("span store: count pruned spans: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return trace.PruneReport{}, fmt.Errorf("span store: commit prune: %w", err)
	}
	return report, nil
}
