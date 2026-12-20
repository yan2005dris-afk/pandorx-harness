package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
)

// LineageProviderSession is one active provider handle of a lineage with the
// durable state of its owner. Reconcile decides with these facts, never with
// a live process: a lineage that cannot resume anymore leaves its handle
// orphaned (ADR 0048, A45 WU4).
type LineageProviderSession struct {
	LineageID   string
	State       sdomain.State
	Session     orchestration.ProviderSession
	JobID       string
	JobState    string
	JobTerminal bool
}

// ListProviderSessionOwners returns every active provider handle kept by a
// lineage: the typed identity or the legacy string of its sealed steps and
// plan revisions, deduplicated by opaque id and excluding tombstoned ones.
// Each entry carries the newest Job of the lineage and whether every Job of
// it is terminal. It only reads.
func (s *LineageStoreSQLite) ListProviderSessionOwners(ctx context.Context) ([]LineageProviderSession, error) {
	if s.db == nil {
		return nil, fmt.Errorf("storage: database is not open")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, state, payload FROM lineages ORDER BY id ASC;`)
	if err != nil {
		return nil, fmt.Errorf("storage: list lineage sessions: %w", err)
	}
	type storedLineage struct {
		id, state string
		handles   []orchestration.ProviderSession
	}
	var stored []storedLineage
	for rows.Next() {
		var id, state, payload string
		if err := rows.Scan(&id, &state, &payload); err != nil {
			_ = rows.Close()
			return nil, err
		}
		var l orchestration.Lineage
		if err := json.Unmarshal([]byte(payload), &l); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("storage: decode lineage %q: %w", id, err)
		}
		if handles := lineageActiveSessions(&l); len(handles) > 0 {
			stored = append(stored, storedLineage{id: id, state: state, handles: handles})
		}
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// The cursor above is closed before reading the Jobs: the pool may hold a
	// single connection, and a nested query would wait on itself forever.
	var owners []LineageProviderSession
	for _, lineage := range stored {
		jobID, jobState, jobTerminal, err := s.lineageJobFacts(ctx, lineage.id)
		if err != nil {
			return nil, err
		}
		for _, handle := range lineage.handles {
			owners = append(owners, LineageProviderSession{
				LineageID: lineage.id, State: sdomain.State(lineage.state), Session: handle,
				JobID: jobID, JobState: jobState, JobTerminal: jobTerminal,
			})
		}
	}
	return owners, nil
}

// lineageActiveSessions returns the handles of a lineage that are neither
// tombstoned nor empty, once per opaque id: a resumed step and its plan
// revision repeat the same one.
func lineageActiveSessions(l *orchestration.Lineage) []orchestration.ProviderSession {
	if l == nil {
		return nil
	}
	owner := orchestration.SessionOwner{Kind: orchestration.SessionOwnerLineage, ID: l.ID}
	seen := map[string]bool{}
	var out []orchestration.ProviderSession
	add := func(id string, typed *orchestration.ProviderSession) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] || orchestration.ProviderSessionTombstoned(l.ClosedProviderSessions, owner, id) {
			return
		}
		seen[id] = true
		if typed != nil && typed.ID == id {
			out = append(out, *typed)
			return
		}
		out = append(out, orchestration.ProviderSession{ID: id})
	}
	for _, step := range l.Steps {
		if step == nil {
			continue
		}
		id := step.ProviderSessionID
		if step.ProviderSession != nil && step.ProviderSession.ID != "" {
			id = step.ProviderSession.ID
		}
		add(id, step.ProviderSession)
	}
	for i := range l.PlanRevisions {
		rev := &l.PlanRevisions[i]
		id := rev.ProviderSessionID
		if rev.ProviderSession != nil && rev.ProviderSession.ID != "" {
			id = rev.ProviderSession.ID
		}
		add(id, rev.ProviderSession)
	}
	return out
}

// lineageJobFacts returns the newest Job of the lineage and whether every Job
// that references it is terminal. No Job at all is reported as absent.
func (s *LineageStoreSQLite) lineageJobFacts(ctx context.Context, lineageID string) (id, state string, terminal bool, err error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, state FROM delegation_jobs WHERE lineage_id = ? ORDER BY seq DESC;`, lineageID)
	if err != nil {
		return "", "", false, fmt.Errorf("storage: read the jobs of lineage %q: %w", lineageID, err)
	}
	defer rows.Close()
	terminal = true
	found := false
	for rows.Next() {
		var jobID, jobState string
		if err := rows.Scan(&jobID, &jobState); err != nil {
			return "", "", false, err
		}
		if !found {
			id, state, found = jobID, jobState, true
		}
		if !project.DelegateJobState(jobState).Terminal() {
			terminal = false
		}
	}
	if err := rows.Err(); err != nil {
		return "", "", false, err
	}
	if !found {
		return "", "", false, nil
	}
	return id, state, terminal, nil
}

// CloseProviderSessions records a tombstone for each id on its lineage and
// saves it once (ADR 0048 D5). It returns the ids that got a new tombstone; a
// handle already closed is a no-op. The store must be configured with the
// artifact store so a bounded payload is hydrated and re-bounded without
// losing content.
func (s *LineageStoreSQLite) CloseProviderSessions(ctx context.Context, lineageID string, ids []string, cause orchestration.SessionCloseCause, at time.Time) ([]string, error) {
	l, err := s.Load(ctx, lineageID)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, nil
	}
	var closed []string
	for _, id := range ids {
		if l.CloseProviderSession(id, cause, at) {
			closed = append(closed, id)
		}
	}
	if len(closed) == 0 {
		return nil, nil
	}
	if err := s.Save(ctx, l); err != nil {
		return nil, err
	}
	return closed, nil
}
