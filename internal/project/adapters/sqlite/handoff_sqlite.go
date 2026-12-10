package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// ClaimHandoff appends at most one delivery for the selected ticket. The first
// SQL statement takes the writer lock before checking other CLI/MCP deliveries.
func (r *ProjectRepositorySQLite) ClaimHandoff(ctx context.Context, entry *project.WorkLogEntry) (bool, error) {
	if entry == nil || entry.Kind != project.WorkKindHandoff || len(entry.DependsOn) != 1 {
		return false, fmt.Errorf("expected a handoff for one ticket")
	}
	if err := entry.Validate(); err != nil {
		return false, err
	}
	payload, err := json.Marshal(entry)
	if err != nil {
		return false, err
	}
	claimed := false
	err = r.db.WithTx(ctx, func(tx *sql.Tx) error {
		const insert = `INSERT INTO project_work_log(seq,id,kind,status,payload,created_at)
 SELECT n, ?, ?, ?, json_set(?, '$.seq', n), ?
 FROM (SELECT coalesce(max(seq),0)+1 AS n FROM project_work_log)
 WHERE NOT EXISTS (SELECT 1 FROM project_work_log w, json_each(w.payload,'$.depends_on') d
                   WHERE w.kind=? AND d.value=?)
 RETURNING seq`
		var seq uint64
		now := time.Now().UTC()
		err := tx.QueryRowContext(ctx, insert, entry.ID, entry.Kind, entry.Status, string(payload), now, entry.Kind, entry.DependsOn[0]).Scan(&seq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		state := project.ProjectState{}
		var raw string
		err = tx.QueryRowContext(ctx, "SELECT payload FROM project_state WHERE id=?", stateKey).Scan(&raw)
		if err == nil {
			if err = json.Unmarshal([]byte(raw), &state); err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		state.LastWorkSeq = seq
		if err := state.Validate(); err != nil {
			return err
		}
		body, err := json.Marshal(state)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO project_state(id,payload,updated_at) VALUES(?,?,?)
 ON CONFLICT(id) DO UPDATE SET payload=excluded.payload,updated_at=excluded.updated_at`, stateKey, string(body), now)
		claimed = err == nil
		return err
	})
	return claimed && err == nil, err
}
