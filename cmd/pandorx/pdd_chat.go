package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	chat "github.com/yan2005dris-afk/pandorx/internal/chat/domain"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

// chatSequenceSchemaVersion is the workspace schema that added the per-session
// message sequence (ADR 0041 D4). Before it every row is unsequenced by design.
const chatSequenceSchemaVersion = 20

// openChatReadDB opens the workspace database read-only when it exists and
// carries the chat tables. It never migrates: a workspace without them has no
// conversation to report.
func openChatReadDB(ctx context.Context, rootDir string) (*sqlite.DB, error) {
	path, err := storage.ProjectDBPath(rootDir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read workspace database %s: %w", path, err)
	}
	db, err := sqlite.OpenReadOnly(path)
	if err != nil {
		return nil, err
	}
	var tables int
	err = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('chat_sessions', 'chat_messages')`).Scan(&tables)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("inspect chat tables of %s: %w", path, err)
	}
	if tables < 2 {
		_ = db.Close()
		return nil, nil
	}
	return db, nil
}

// chatFindings is R8: the persisted conversations must be readable and their
// identity and order must resolve. It is read-only: it never migrates,
// deletes or repairs, and no finding is auto-fixable.
func chatFindings(ctx context.Context, rootDir string) ([]pdd_doctor.Finding, error) {
	db, err := openChatReadDB(ctx, rootDir)
	if err != nil || db == nil {
		return nil, err
	}
	defer db.Close()

	var findings []pdd_doctor.Finding
	add := func(path, detail string) {
		findings = append(findings, pdd_doctor.Finding{
			Rule: pdd_doctor.R8, Path: path, Suggestion: pdd_doctor.SuggestionReviewManually, Detail: detail,
		})
	}

	rows, err := db.QueryContext(ctx, `
SELECT s.id, s.payload, COUNT(m.id)
FROM chat_sessions s LEFT JOIN chat_messages m ON m.session_id = s.id
GROUP BY s.id, s.payload ORDER BY s.id;`)
	if err != nil {
		return nil, err
	}
	type storedSession struct {
		id, payload string
		messages    int
	}
	var sessions []storedSession
	for rows.Next() {
		var s storedSession
		if err := rows.Scan(&s.id, &s.payload, &s.messages); err != nil {
			_ = rows.Close()
			return nil, err
		}
		sessions = append(sessions, s)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, stored := range sessions {
		path := "sqlite:chat_sessions/" + stored.id
		var sess chat.ChatSession
		if err := json.Unmarshal([]byte(stored.payload), &sess); err != nil {
			add(path, fmt.Sprintf("session payload is not readable JSON: %v", err))
			continue
		}
		if !chat.SupportedChatSchema(sess.Schema) {
			add(path, fmt.Sprintf("session payload schema %q is not supported; this build reads v1, v2, v3 and v4", sess.Schema))
		}
		// The handle names a provider conversation; without a persisted turn
		// nothing in this workspace shows what it contains. It is redacted:
		// a report names the finding, never the whole opaque handle
		// (ADR 0013). The rule is shared with the reconcile command, which
		// closes exactly what this finding reports (A45 WU4).
		if handle := sess.EffectiveProviderSession(); orchestration.ChatProviderSessionWithoutMessages(handle, stored.messages) {
			add(path, fmt.Sprintf("session stores provider handle %q but has no persisted message; the handle may belong to a cleared or never-written conversation", orchestration.RedactProviderSessionID(handle.ID)))
		}
		if sess.TaskID == "" {
			continue
		}
		messages, err := db.QueryContext(ctx, `SELECT id, payload FROM chat_messages WHERE session_id = ? ORDER BY created_at, id`, stored.id)
		if err != nil {
			return nil, err
		}
		for messages.Next() {
			var id, payload string
			if err := messages.Scan(&id, &payload); err != nil {
				_ = messages.Close()
				return nil, err
			}
			var msg chat.ChatMessage
			if err := json.Unmarshal([]byte(payload), &msg); err != nil {
				add("sqlite:chat_messages/"+stored.id+"/"+id, fmt.Sprintf("message payload is not readable JSON: %v", err))
				continue
			}
			if msg.TaskID == "" {
				add("sqlite:chat_messages/"+stored.id+"/"+id, fmt.Sprintf("message lives in the conversation of task %q but carries no task identity", sess.TaskID))
			}
		}
		if err := messages.Close(); err != nil {
			return nil, err
		}
		if err := messages.Err(); err != nil {
			return nil, err
		}
	}

	var hasTasks int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'tasks'`).Scan(&hasTasks); err != nil {
		return nil, err
	}
	if hasTasks > 0 {
		tasks, err := db.QueryContext(ctx, `
SELECT t.slug, t.chat_session_id FROM tasks t
WHERE t.chat_session_id <> ''
  AND NOT EXISTS (SELECT 1 FROM chat_sessions s WHERE s.id = t.chat_session_id)
ORDER BY t.slug;`)
		if err != nil {
			return nil, err
		}
		for tasks.Next() {
			var slug, sessionID string
			if err := tasks.Scan(&slug, &sessionID); err != nil {
				_ = tasks.Close()
				return nil, err
			}
			add("sqlite:tasks/"+slug, fmt.Sprintf("task points at chat session %q, which does not exist", sessionID))
		}
		if err := tasks.Close(); err != nil {
			return nil, err
		}
		if err := tasks.Err(); err != nil {
			return nil, err
		}
	}

	version, err := db.SchemaVersion(ctx, sqlite.ScopeWorkspace)
	if err != nil {
		return nil, err
	}
	if version >= chatSequenceSchemaVersion {
		unsequenced, err := db.QueryContext(ctx, `SELECT session_id, id FROM chat_messages WHERE seq IS NULL ORDER BY session_id, created_at, id`)
		if err != nil {
			return nil, err
		}
		for unsequenced.Next() {
			var sessionID, id string
			if err := unsequenced.Scan(&sessionID, &id); err != nil {
				_ = unsequenced.Close()
				return nil, err
			}
			add("sqlite:chat_messages/"+sessionID+"/"+id, "message has no sequence although the workspace schema is v20; an older binary wrote it after the migration filled the history, so it sorts after every sequenced message")
		}
		if err := unsequenced.Close(); err != nil {
			return nil, err
		}
		if err := unsequenced.Err(); err != nil {
			return nil, err
		}
	}
	return findings, nil
}
