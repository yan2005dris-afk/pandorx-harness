package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/native_fallback"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

type NativeFallbackSQLite struct {
	DB *sql.DB
}

var _ native_fallback.Store = NativeFallbackSQLite{}

func (s NativeFallbackSQLite) Reserve(ctx context.Context, r orchestration.NativeFallbackRecord) error {
	result, err := s.DB.ExecContext(ctx, `
		INSERT INTO native_fallback_attempts (id, unit, session, runtime, cause, state)
		VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		r.ID, r.Unit, r.Session, r.Runtime, r.Cause, r.State)
	if err != nil {
		return err
	}
	return requireNativeFallbackChange(result, "unit already attempted or host session has an active fallback")
}

func (s NativeFallbackSQLite) Finish(ctx context.Context, id, session, state, agentID string, evidence []string) error {
	payload, err := json.Marshal(evidence)
	if err != nil {
		return err
	}
	result, err := s.DB.ExecContext(ctx, `
		UPDATE native_fallback_attempts SET state = ?, agent_id = ?, evidence = ?
		WHERE id = ? AND session = ? AND state IN ('reserved', 'indeterminate')`,
		state, agentID, string(payload), id, session)
	if err != nil {
		return err
	}
	return requireNativeFallbackChange(result, "no active fallback for this attempt and session")
}

func (s NativeFallbackSQLite) Get(ctx context.Context, id, session string) (orchestration.NativeFallbackRecord, error) {
	var r orchestration.NativeFallbackRecord
	var evidence string
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, unit, session, runtime, cause, state, agent_id, evidence
		FROM native_fallback_attempts WHERE id = ? AND session = ?`, id, session).
		Scan(&r.ID, &r.Unit, &r.Session, &r.Runtime, &r.Cause, &r.State, &r.AgentID, &evidence)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal([]byte(evidence), &r.Evidence)
}

// ListActive returns the reservations still owned by a host: reserved ones and
// the indeterminate ones that keep their session until an outcome is proven.
func (s NativeFallbackSQLite) ListActive(ctx context.Context) ([]orchestration.NativeFallbackRecord, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, unit, session, runtime, cause, state, agent_id, evidence
		FROM native_fallback_attempts WHERE state IN ('reserved', 'indeterminate')
		ORDER BY unit ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	records := []orchestration.NativeFallbackRecord{}
	for rows.Next() {
		var r orchestration.NativeFallbackRecord
		var evidence string
		if err := rows.Scan(&r.ID, &r.Unit, &r.Session, &r.Runtime, &r.Cause, &r.State, &r.AgentID, &evidence); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(evidence), &r.Evidence); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	return records, rows.Err()
}

// Reconcile records an administrative outcome for a stale reservation without
// the original session. It never overwrites a terminal row and repeating the
// same note is idempotent. An indeterminate outcome deliberately keeps the
// host session reserved: an unproven stop must not free it.
func (s NativeFallbackSQLite) Reconcile(ctx context.Context, id, state, evidence, actor string) (orchestration.NativeFallbackRecord, error) {
	var record orchestration.NativeFallbackRecord
	var storedState, storedEvidence string
	err := s.DB.QueryRowContext(ctx, `
		SELECT id, unit, session, runtime, cause, state, agent_id, evidence
		FROM native_fallback_attempts WHERE id = ?`, id).
		Scan(&record.ID, &record.Unit, &record.Session, &record.Runtime, &record.Cause, &storedState, &record.AgentID, &storedEvidence)
	if err != nil {
		if err == sql.ErrNoRows {
			return record, fmt.Errorf("native fallback: reservation %q not found", id)
		}
		return record, err
	}
	if storedState != orchestration.NativeReserved && storedState != orchestration.NativeIndeterminate {
		return record, fmt.Errorf("native fallback: reservation %q is already %s", id, storedState)
	}
	if err := json.Unmarshal([]byte(storedEvidence), &record.Evidence); err != nil {
		return record, err
	}
	record.State = storedState
	note := "reconciled by " + actor + ": " + evidence
	if slices.Contains(record.Evidence, note) {
		return record, nil
	}
	record.Evidence = append(record.Evidence, note)
	payload, err := json.Marshal(record.Evidence)
	if err != nil {
		return record, err
	}
	result, err := s.DB.ExecContext(ctx, `
		UPDATE native_fallback_attempts SET state = ?, evidence = ?
		WHERE id = ? AND state = ?`, state, string(payload), id, storedState)
	if err != nil {
		return record, err
	}
	if err := requireNativeFallbackChange(result, "reservation changed while it was reconciled"); err != nil {
		return record, err
	}
	record.State = state
	return record, nil
}

func requireNativeFallbackChange(result sql.Result, problem string) error {
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return fmt.Errorf("native fallback: %s", problem)
	}
	return err
}
