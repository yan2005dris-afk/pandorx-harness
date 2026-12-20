package sqlite

import (
	"context"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
)

// ProviderSessionOwner is one chat conversation and the provider handle it
// still keeps. OwnerExists is false for a conversation id that only survives
// as messages: its row is gone, and with it any handle, so reconciliation can
// report it but never close it.
type ProviderSessionOwner struct {
	SessionID   string
	Session     *orchestration.ProviderSession
	Messages    int
	OwnerExists bool
}

// ListProviderSessionOwners returns every chat conversation with an active
// provider handle (a tombstoned or cleared handle is not effective anymore)
// plus every conversation id that only exists as messages. It only reads: the
// caller decides what to close.
func (r *ChatRepositorySQLite) ListProviderSessionOwners(ctx context.Context) ([]ProviderSessionOwner, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT s.id, s.payload, COUNT(m.id)
FROM chat_sessions s LEFT JOIN chat_messages m ON m.session_id = s.id
GROUP BY s.id, s.payload ORDER BY s.id;`)
	if err != nil {
		return nil, err
	}
	var owners []ProviderSessionOwner
	for rows.Next() {
		var id, raw string
		var messages int
		if err := rows.Scan(&id, &raw, &messages); err != nil {
			_ = rows.Close()
			return nil, err
		}
		sess, err := decodeSession(raw)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		handle := sess.EffectiveProviderSession()
		if handle == nil {
			continue
		}
		owners = append(owners, ProviderSessionOwner{SessionID: id, Session: handle, Messages: messages, OwnerExists: true})
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	orphanRows, err := r.db.QueryContext(ctx, `
SELECT m.session_id, COUNT(m.id)
FROM chat_messages m LEFT JOIN chat_sessions s ON s.id = m.session_id
WHERE s.id IS NULL GROUP BY m.session_id ORDER BY m.session_id;`)
	if err != nil {
		return nil, err
	}
	defer orphanRows.Close()
	for orphanRows.Next() {
		var id string
		var messages int
		if err := orphanRows.Scan(&id, &messages); err != nil {
			return nil, err
		}
		owners = append(owners, ProviderSessionOwner{SessionID: id, Messages: messages})
	}
	return owners, orphanRows.Err()
}
