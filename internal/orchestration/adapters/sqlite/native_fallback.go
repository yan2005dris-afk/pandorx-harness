package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/native_fallback"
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

func requireNativeFallbackChange(result sql.Result, problem string) error {
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return fmt.Errorf("native fallback: %s", problem)
	}
	return err
}
