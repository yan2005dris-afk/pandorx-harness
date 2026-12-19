package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/shared/platform/storage"
)

var (
	_ run_flow.LineageSink       = (*LineageStoreSQLite)(nil)
	_ orchestration.LineageStore = (*LineageStoreSQLite)(nil)
)

// LineageArtifactOwner is the artifact owner of the lineage payloads: step
// outputs and review baselines stored next to the lineage database.
const LineageArtifactOwner = "lineage"

// LineageOutputMediaType is the media type of a stored step output or review
// baseline: opaque text the owner hands back byte for byte.
const LineageOutputMediaType = "text/plain"

// LineageStoreSQLite is an SQLite-backed LineageStore and LineageSink.
type LineageStoreSQLite struct {
	db        *platsqlite.DB
	artifacts *storage.ArtifactStore
}

// NewLineageStoreSQLite returns a new LineageStoreSQLite instance.
func NewLineageStoreSQLite(db *platsqlite.DB) *LineageStoreSQLite {
	return &LineageStoreSQLite{db: db}
}

// WithArtifacts makes the store bound large payload content by reference: the
// full bytes go to store and the payload keeps a declared preview plus the
// reference. Without a store every payload stays inline (legacy behavior).
func (s *LineageStoreSQLite) WithArtifacts(store *storage.ArtifactStore) *LineageStoreSQLite {
	s.artifacts = store
	return s
}

// DB returns the underlying SQLite DB.
func (s *LineageStoreSQLite) DB() *platsqlite.DB {
	return s.db
}

// lineagePayload shadows the steps of the in-memory lineage with the bounded
// copies that are persisted. The embedded pointer keeps every other field as
// it is, without copying the lineage's lock.
type lineagePayload struct {
	*orchestration.Lineage
	Steps []*orchestration.StepRecord `json:"steps"`
}

// Save writes a lineage and all its step records to the database. When an
// artifact store is configured, a large step output or review baseline is
// stored once and the payload keeps a declared preview and its reference; the
// lineage in memory is not modified (ADR 0047 D5).
func (s *LineageStoreSQLite) Save(ctx context.Context, l *orchestration.Lineage) error {
	if s.db == nil {
		return fmt.Errorf("storage: database is not open")
	}
	if l == nil {
		return fmt.Errorf("storage: lineage is nil")
	}
	if l.ID == "" {
		return fmt.Errorf("storage: lineage ID is required")
	}

	payload, steps, err := s.boundedPayload(l)
	if err != nil {
		return err
	}

	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		upsertLineage := `
INSERT INTO lineages (id, flow_name, task, state, status, created_at, completed_at, payload)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	flow_name = excluded.flow_name,
	task = excluded.task,
	state = excluded.state,
	status = excluded.status,
	completed_at = excluded.completed_at,
	payload = excluded.payload;
`
		var completedAt sql.NullTime
		if !l.CompletedAt.IsZero() {
			completedAt = sql.NullTime{Time: l.CompletedAt, Valid: true}
		}

		createdAt := l.StartedAt
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}

		_, err := tx.ExecContext(ctx, upsertLineage,
			l.ID, l.FlowName, l.Task, string(l.State), string(l.Status),
			createdAt, completedAt, string(payload),
		)
		if err != nil {
			return fmt.Errorf("storage: save lineage: %w", err)
		}

		// Also persist steps relationally into step_records
		upsertStep := `
INSERT INTO step_records (step_id, lineage_id, sequence, kind, lens, provider, model, identity, started_at, sealed_at, payload)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(step_id) DO UPDATE SET
	sequence = excluded.sequence,
	kind = excluded.kind,
	lens = excluded.lens,
	provider = excluded.provider,
	model = excluded.model,
	identity = excluded.identity,
	started_at = excluded.started_at,
	sealed_at = excluded.sealed_at,
	payload = excluded.payload;
`
		for _, step := range steps {
			if step == nil {
				continue
			}
			stepPayload, err := json.Marshal(step)
			if err != nil {
				return fmt.Errorf("storage: marshal step %q: %w", step.StepID, err)
			}
			startedAt := step.StartedAt
			if startedAt.IsZero() {
				startedAt = time.Now().UTC()
			}
			sealedAt := step.SealedAt
			if sealedAt.IsZero() {
				sealedAt = time.Now().UTC()
			}
			_, err = tx.ExecContext(ctx, upsertStep,
				step.StepID, step.LineageID, step.Sequence, string(step.Kind), string(step.Lens),
				step.Provider, step.Model, step.Identity, startedAt, sealedAt, string(stepPayload),
			)
			if err != nil {
				return fmt.Errorf("storage: save step %q: %w", step.StepID, err)
			}
		}

		return nil
	})
}

// boundedPayload returns the lineage payload to persist and the step copies
// it carries. A payload that needs no bound keeps the exact bytes of the
// lineage; a bounded one shadows only its steps.
func (s *LineageStoreSQLite) boundedPayload(l *orchestration.Lineage) ([]byte, []*orchestration.StepRecord, error) {
	steps := make([]*orchestration.StepRecord, 0, len(l.Steps))
	bounded := false
	for _, step := range l.Steps {
		projected, changed, err := s.boundStep(step)
		if err != nil {
			return nil, nil, err
		}
		bounded = bounded || changed
		steps = append(steps, projected)
	}
	if !bounded {
		payload, err := json.Marshal(l)
		if err != nil {
			return nil, nil, fmt.Errorf("storage: marshal lineage: %w", err)
		}
		return payload, l.Steps, nil
	}
	payload, err := json.Marshal(lineagePayload{Lineage: l, Steps: steps})
	if err != nil {
		return nil, nil, fmt.Errorf("storage: marshal lineage: %w", err)
	}
	return payload, steps, nil
}

// boundStep returns the copy of a step as it is persisted. A large output or
// review baseline is written to the artifact store and replaced by a declared
// preview plus the reference. The input step is never modified.
func (s *LineageStoreSQLite) boundStep(step *orchestration.StepRecord) (*orchestration.StepRecord, bool, error) {
	if step == nil || s.artifacts == nil {
		return step, false, nil
	}
	projected := *step
	changed := false
	if preview, summary := sdomain.BoundOutput(projected.Output, sdomain.DefaultPreviewBytes); summary.Truncated {
		ref, err := s.artifacts.Write(LineageOutputMediaType, []byte(projected.Output))
		if err != nil {
			return nil, false, fmt.Errorf("storage: store the output of step %q: %w", step.StepID, err)
		}
		projected.Output, projected.OutputRef, projected.OutputSummary = preview, &ref, &summary
		changed = true
	}
	if ws := projected.ReviewWorkspace; ws != nil {
		if _, summary := sdomain.BoundOutput(ws.Baseline, sdomain.DefaultPreviewBytes); summary.Truncated {
			ref, err := s.artifacts.Write(LineageOutputMediaType, []byte(ws.Baseline))
			if err != nil {
				return nil, false, fmt.Errorf("storage: store the review baseline of step %q: %w", step.StepID, err)
			}
			copied := *ws
			copied.BaselineRef, copied.Baseline = &ref, ""
			projected.ReviewWorkspace = &copied
			changed = true
		}
	}
	return &projected, changed, nil
}

// Load reads the snapshot stored under id and decodes it back into a Lineage.
// Returns (nil, nil) when no snapshot exists for id.
//
// A bounded payload is hydrated from its references before returning: the
// caller reads the same whole outputs the run sealed. Without a configured
// artifact store the preview and its summary are returned as they were
// stored, so a cut is visible but never silent.
//
// A reference whose object is gone is a hard typed error
// (ErrArtifactNotFound), never a fallback to the stored preview (ADR 0047 D6).
func (s *LineageStoreSQLite) Load(ctx context.Context, id string) (*orchestration.Lineage, error) {
	if s.db == nil {
		return nil, fmt.Errorf("storage: database is not open")
	}
	if id == "" {
		return nil, fmt.Errorf("storage: lineage ID is required")
	}

	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT payload FROM lineages WHERE id = ?;", id).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("storage: load lineage %q: %w", id, err)
	}

	var l orchestration.Lineage
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		return nil, fmt.Errorf("storage: unmarshal lineage %q: %w", id, err)
	}
	if err := s.hydrate(ctx, &l); err != nil {
		return nil, err
	}
	return &l, nil
}

// hydrate restores every referenced output and review baseline of a lineage.
// The store verifies the bytes against the reference; the summary is checked
// too, so a tampered reference is a typed error and never different content
// presented as the step's output (ADR 0047 D6).
func (s *LineageStoreSQLite) hydrate(ctx context.Context, l *orchestration.Lineage) error {
	if s.artifacts == nil {
		return nil
	}
	for _, step := range l.Steps {
		if step == nil {
			continue
		}
		if step.OutputRef != nil {
			content, err := s.artifacts.Resolve(ctx, *step.OutputRef)
			if err != nil {
				return fmt.Errorf("storage: resolve the output of step %q: %w", step.StepID, err)
			}
			if step.OutputSummary != nil && sdomain.ArtifactHash(content) != step.OutputSummary.SourceHash {
				return fmt.Errorf("%w: the output of step %q does not match its summary", sdomain.ErrArtifactCorrupt, step.StepID)
			}
			step.Output = string(content)
		}
		if ws := step.ReviewWorkspace; ws != nil && ws.BaselineRef != nil {
			content, err := s.artifacts.Resolve(ctx, *ws.BaselineRef)
			if err != nil {
				return fmt.Errorf("storage: resolve the review baseline of step %q: %w", step.StepID, err)
			}
			ws.Baseline = string(content)
		}
	}
	return nil
}

// List returns the ids of every lineage stored in the database, in lexicographic order.
func (s *LineageStoreSQLite) List(ctx context.Context) ([]string, error) {
	if s.db == nil {
		return nil, fmt.Errorf("storage: database is not open")
	}

	rows, err := s.db.QueryContext(ctx, "SELECT id FROM lineages ORDER BY id ASC;")
	if err != nil {
		return nil, fmt.Errorf("storage: list lineages: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}
