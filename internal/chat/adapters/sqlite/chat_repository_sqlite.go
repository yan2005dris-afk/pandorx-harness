package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/chat/app/manage_session"
	"github.com/yan2005dris-afk/pandorx/internal/chat/app/send_message"
	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

// ChatRepositorySQLite is the SQLite-backed implementation of send_message.ChatRepository
// and manage_session.SessionRepository.
type ChatRepositorySQLite struct {
	db *platsqlite.DB
}

// Ensure compile-time interface satisfaction per ADR 0020.
var (
	_ send_message.ChatRepository      = (*ChatRepositorySQLite)(nil)
	_ manage_session.SessionRepository = (*ChatRepositorySQLite)(nil)
)

// NewChatRepositorySQLite wires a chat repository to an existing SQLite DB.
func NewChatRepositorySQLite(db *platsqlite.DB) *ChatRepositorySQLite {
	return &ChatRepositorySQLite{db: db}
}

// decodeMessage decodes a stored message and rejects payload versions this
// build does not know. Legacy payloads without a schema stay readable.
func decodeMessage(raw string) (*chat.ChatMessage, error) {
	var msg chat.ChatMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		return nil, fmt.Errorf("chat repository: decode message: %w", err)
	}
	if !chat.SupportedChatSchema(msg.Schema) {
		return nil, fmt.Errorf("chat repository: message schema %q is not supported", msg.Schema)
	}
	return &msg, nil
}

// decodeSession decodes a stored session and rejects payload versions this
// build does not know.
func decodeSession(raw string) (*chat.ChatSession, error) {
	var sess chat.ChatSession
	if err := json.Unmarshal([]byte(raw), &sess); err != nil {
		return nil, fmt.Errorf("chat repository: decode session: %w", err)
	}
	if !chat.SupportedChatSchema(sess.Schema) {
		return nil, fmt.Errorf("chat repository: session schema %q is not supported", sess.Schema)
	}
	return &sess, nil
}

// SaveMessage persists a chat message and updates the owning session
// atomically.
//
// A new message receives the next sequence of its session; re-saving an
// existing message keeps the assigned sequence, so an edit never reorders the
// conversation (ADR 0041 D4). The session must already exist: a message
// carries no workspace, so the repository cannot create a valid session for
// it. Callers ensure the session first (EnsureSession) and the repository
// never stores an empty workspace.
func (r *ChatRepositorySQLite) SaveMessage(ctx context.Context, msg *chat.ChatMessage) error {
	if msg == nil {
		return fmt.Errorf("chat repository: message is nil")
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = time.Now().UTC()
	} else {
		// SQLite compares TIMESTAMP text lexicographically; normalizing to
		// UTC keeps that comparison chronological.
		msg.CreatedAt = msg.CreatedAt.UTC()
	}
	if msg.Schema == "" {
		msg.Schema = chat.ChatSchema
	}
	if err := msg.Validate(); err != nil {
		return err
	}

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("chat repository: marshal message: %w", err)
	}

	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		// The insert is the first statement of the transaction on purpose: it
		// takes SQLite's single write lock before reading MAX(seq), so two
		// connections saving into the same session serialize and never read
		// the same last sequence. A read before the write would pin an older
		// snapshot and the second writer would fail instead of waiting.
		res, err := tx.ExecContext(ctx, `
INSERT INTO chat_messages (session_id, id, created_at, seq, payload)
VALUES (?, ?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM chat_messages WHERE session_id = ?), ?)
ON CONFLICT(session_id, id) DO NOTHING;`,
			msg.SessionID, msg.ID, msg.CreatedAt, msg.SessionID, string(payload))
		if err != nil {
			return fmt.Errorf("chat repository: put message: %w", err)
		}
		inserted, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("chat repository: count message insert: %w", err)
		}

		var raw string
		err = tx.QueryRowContext(ctx, "SELECT payload FROM chat_sessions WHERE id = ?;", msg.SessionID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			// The insert above is rolled back with the transaction.
			return fmt.Errorf("chat repository: session %q does not exist; ensure it before saving messages", msg.SessionID)
		} else if err != nil {
			return fmt.Errorf("chat repository: get session: %w", err)
		}
		sess, err := decodeSession(raw)
		if err != nil {
			return err
		}

		if inserted == 0 {
			// Re-saving an existing message replaces its content and
			// identity, but it is not a new turn: the count stays and the
			// assigned sequence is kept, so the message never moves.
			if _, err := tx.ExecContext(ctx, `
UPDATE chat_messages SET created_at = ?, payload = ?
WHERE session_id = ? AND id = ?;`,
				msg.CreatedAt, string(payload), msg.SessionID, msg.ID); err != nil {
				return fmt.Errorf("chat repository: update message: %w", err)
			}
		} else {
			sess.MessageCount++
		}

		if msg.CreatedAt.After(sess.UpdatedAt) {
			sess.UpdatedAt = msg.CreatedAt
		}
		updated, err := json.Marshal(sess)
		if err != nil {
			return fmt.Errorf("chat repository: marshal session: %w", err)
		}
		_, err = tx.ExecContext(ctx, "UPDATE chat_sessions SET payload = ?, updated_at = ? WHERE id = ?;",
			string(updated), sess.UpdatedAt, msg.SessionID)
		return err
	})
}

// ListMessages returns up to limit messages from sessionID in conversation
// order. limit <= 0 returns every message.
//
// The order is the per-session sequence assigned by SaveMessage (ADR 0041 D4),
// never the random id; created_at stays as provenance. A row without a
// sequence was written by a binary older than the sequence: it forms a fallback
// group ordered by (created_at, id), read after the sequenced group and treated
// as the newest by a limited read because only an old binary can write one
// after the migration filled the history.
//
// The order and the limit are resolved by SQLite, so a limited read never
// loads the whole conversation.
func (r *ChatRepositorySQLite) ListMessages(ctx context.Context, sessionID string, limit int) ([]chat.ChatMessage, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("chat repository: sessionID is required")
	}

	query := `SELECT payload FROM chat_messages WHERE session_id = ?
ORDER BY seq IS NULL, seq, created_at, id`
	args := []any{sessionID}
	if limit > 0 {
		// Read the newest page first, then restore conversation order.
		query = `SELECT payload FROM (
	SELECT payload, seq, created_at, id FROM chat_messages WHERE session_id = ?
	ORDER BY seq IS NULL DESC, seq DESC, created_at DESC, id DESC
	LIMIT ?
) ORDER BY seq IS NULL, seq, created_at, id`
		args = append(args, limit)
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []chat.ChatMessage
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		msg, err := decodeMessage(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, *msg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ReplaceRange persists the compaction artifact that replaces a range in the
// replay view. The originals are kept: the artifact is a reference, and the
// projection that hides the range is compact_context.EffectiveMessages.
func (r *ChatRepositorySQLite) ReplaceRange(ctx context.Context, artifact *chat.ChatMessage) error {
	if artifact == nil || artifact.Compaction == nil || len(artifact.Compaction.Replaces) == 0 {
		return fmt.Errorf("chat repository: compaction artifact must reference a range")
	}
	return r.SaveMessage(ctx, artifact)
}

// ClearSession removes every message belonging to sessionID, resets its
// MessageCount to zero and closes its provider session: the handle is retired
// with a tombstone and never survives the clear (ADR 0048 D5-D6).
func (r *ChatRepositorySQLite) ClearSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return fmt.Errorf("chat repository: sessionID is required")
	}

	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM chat_messages WHERE session_id = ?;", sessionID); err != nil {
			return fmt.Errorf("chat repository: delete messages: %w", err)
		}

		var raw string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM chat_sessions WHERE id = ?;", sessionID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}

		sess, err := decodeSession(raw)
		if err != nil {
			return err
		}
		sess.MessageCount = 0
		sess.UpdatedAt = time.Now().UTC()
		sess.CloseProviderSession(orchestration.SessionCloseCleared, sess.UpdatedAt)
		return saveSessionPayload(ctx, tx, sess)
	})
}

// EnsureSession creates the chat.ChatSession if it does not exist yet, or touches its UpdatedAt if it does.
func (r *ChatRepositorySQLite) EnsureSession(ctx context.Context, sess *chat.ChatSession) error {
	if sess == nil {
		return fmt.Errorf("chat repository: session is nil")
	}
	if err := sess.Validate(); err != nil {
		return err
	}
	if sess.Schema == "" {
		sess.Schema = chat.ChatSchema
	}

	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM chat_sessions WHERE id = ?;", sess.ID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			sess.UpdatedAt = time.Now().UTC()
			payload, err := json.Marshal(sess)
			if err != nil {
				return fmt.Errorf("chat repository: marshal session: %w", err)
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO chat_sessions (id, payload, updated_at) VALUES (?, ?, ?);",
				sess.ID, string(payload), sess.UpdatedAt)
			return err
		} else if err != nil {
			return err
		}

		existing, err := decodeSession(raw)
		if err != nil {
			return err
		}
		existing.UpdatedAt = time.Now().UTC()
		if existing.WorkspaceDir == "" {
			existing.WorkspaceDir = sess.WorkspaceDir
		}
		payload, err := json.Marshal(existing)
		if err != nil {
			return fmt.Errorf("chat repository: marshal session: %w", err)
		}
		_, err = tx.ExecContext(ctx, "UPDATE chat_sessions SET payload = ?, updated_at = ? WHERE id = ?;",
			string(payload), existing.UpdatedAt, sess.ID)
		return err
	})
}

// GetSession returns the chat.ChatSession with the given ID, or (nil, nil) when it does not exist.
func (r *ChatRepositorySQLite) GetSession(ctx context.Context, sessionID string) (*chat.ChatSession, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("chat repository: sessionID is required")
	}

	var raw string
	err := r.db.QueryRowContext(ctx, "SELECT payload FROM chat_sessions WHERE id = ?;", sessionID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	return decodeSession(raw)
}

// ListSessions returns all existing chat sessions ordered by updated_at descending.
func (r *ChatRepositorySQLite) ListSessions(ctx context.Context) ([]chat.ChatSession, error) {
	rows, err := r.db.QueryContext(ctx, "SELECT payload FROM chat_sessions ORDER BY updated_at DESC;")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []chat.ChatSession
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		sess, err := decodeSession(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, *sess)
	}
	return out, rows.Err()
}

// DeleteSession closes the provider session of the conversation, removes the
// chat session and its messages, and returns the tombstone it recorded so the
// caller can report the closure (ADR 0048 D6). Deleting a conversation that
// does not exist is a no-op.
func (r *ChatRepositorySQLite) DeleteSession(ctx context.Context, sessionID string) (*orchestration.ProviderSessionTombstone, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("chat repository: sessionID is required")
	}

	var closed *orchestration.ProviderSessionTombstone
	err := r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM chat_sessions WHERE id = ?;", sessionID).Scan(&raw)
		if err == nil {
			sess, decodeErr := decodeSession(raw)
			if decodeErr != nil {
				return decodeErr
			}
			if sess.CloseProviderSession(orchestration.SessionCloseDeleted, time.Now().UTC()) {
				tomb := sess.ClosedProviderSessions[len(sess.ClosedProviderSessions)-1]
				closed = &tomb
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM chat_messages WHERE session_id = ?;", sessionID); err != nil {
			return fmt.Errorf("chat repository: delete messages: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM chat_sessions WHERE id = ?;", sessionID); err != nil {
			return fmt.Errorf("chat repository: delete session: %w", err)
		}
		return nil
	})
	return closed, err
}

// GetProviderSessionID returns the provider-owned session handle stored for the chat session.
func (r *ChatRepositorySQLite) GetProviderSessionID(ctx context.Context, sessionID string) (string, error) {
	sess, err := r.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if sess == nil {
		return "", nil
	}
	return sess.ProviderSessionID, nil
}

// GetProviderSession returns the durable identity stored for the chat
// session. A handle written before identity existed is returned with only its
// id: its owner is unknown until a successful turn adopts it (ADR 0048 D3).
func (r *ChatRepositorySQLite) GetProviderSession(ctx context.Context, sessionID string) (*orchestration.ProviderSession, error) {
	sess, err := r.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return sess.EffectiveProviderSession(), nil
}

// SetProviderSession stores the identity of the chat session and keeps the
// legacy string in sync. A nil identity retires both: a dropped handle is
// never left half-stored.
func (r *ChatRepositorySQLite) SetProviderSession(ctx context.Context, sessionID string, session *orchestration.ProviderSession) error {
	if session != nil {
		if err := session.Validate(); err != nil {
			return fmt.Errorf("chat repository: %w", err)
		}
	}
	return r.updateSession(ctx, sessionID, func(sess *chat.ChatSession) {
		sess.ProviderSession = session
		sess.ProviderSessionID = ""
		if session != nil {
			sess.ProviderSessionID = session.ID
		}
	})
}

// SetProviderSessionID stores the legacy handle. A bare string cannot attest
// owner, provider or model, so it retires any typed identity instead of
// silently disagreeing with it; an empty string clears both.
func (r *ChatRepositorySQLite) SetProviderSessionID(ctx context.Context, sessionID, providerSessionID string) error {
	return r.updateSession(ctx, sessionID, func(sess *chat.ChatSession) {
		sess.ProviderSessionID = providerSessionID
		sess.ProviderSession = nil
	})
}

// CloseProviderSession retires the active provider session of the
// conversation with a tombstone and removes the handle (ADR 0048 D5). A
// conversation without a handle, or one that does not exist, is a no-op:
// closing an unknown handle is not an error.
func (r *ChatRepositorySQLite) CloseProviderSession(ctx context.Context, sessionID string, cause orchestration.SessionCloseCause) error {
	if sessionID == "" {
		return fmt.Errorf("chat repository: sessionID is required")
	}
	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM chat_sessions WHERE id = ?;", sessionID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		sess, err := decodeSession(raw)
		if err != nil {
			return err
		}
		if !sess.CloseProviderSession(cause, time.Now().UTC()) {
			return nil
		}
		return saveSessionPayload(ctx, tx, sess)
	})
}

// updateSession rewrites one stored chat session payload inside a transaction.
func (r *ChatRepositorySQLite) updateSession(ctx context.Context, sessionID string, apply func(*chat.ChatSession)) error {
	if sessionID == "" {
		return fmt.Errorf("chat repository: sessionID is required")
	}

	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var raw string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM chat_sessions WHERE id = ?;", sessionID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("chat repository: session %q not found", sessionID)
		} else if err != nil {
			return err
		}

		sess, err := decodeSession(raw)
		if err != nil {
			return err
		}
		apply(sess)
		return saveSessionPayload(ctx, tx, sess)
	})
}

// saveSessionPayload marshals sess, touches its UpdatedAt and updates its row
// inside tx.
func saveSessionPayload(ctx context.Context, tx *sql.Tx, sess *chat.ChatSession) error {
	sess.UpdatedAt = time.Now().UTC()
	payload, err := json.Marshal(sess)
	if err != nil {
		return fmt.Errorf("chat repository: marshal session: %w", err)
	}
	_, err = tx.ExecContext(ctx, "UPDATE chat_sessions SET payload = ?, updated_at = ? WHERE id = ?;",
		string(payload), sess.UpdatedAt, sess.ID)
	return err
}
