package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	projectinspect "github.com/yan2005dris-afk/pandorx/internal/project/app/inspect"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/profile"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/wizard"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/worklog"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

var (
	_ worklog.Repository             = (*ProjectRepositorySQLite)(nil)
	_ profile.ProfileReader          = (*ProjectRepositorySQLite)(nil)
	_ wizard.DecisionStore           = (*ProjectRepositorySQLite)(nil)
	_ projectinspect.InspectionStore = (*ProjectRepositorySQLite)(nil)
)

const (
	stateKey      = "current"
	inspectionKey = "current"
)

// ProjectRepositorySQLite implements the project repository ports over SQLite.
type ProjectRepositorySQLite struct {
	db *platsqlite.DB
}

// NewProjectRepositorySQLite creates a new ProjectRepositorySQLite.
// The db must be a workspace-scope database (initialized with ScopeWorkspace).
func NewProjectRepositorySQLite(db *platsqlite.DB) *ProjectRepositorySQLite {
	return &ProjectRepositorySQLite{db: db}
}

// DB returns the underlying SQLite DB.
func (r *ProjectRepositorySQLite) DB() *platsqlite.DB {
	return r.db
}

// PutDecision stores a decision under its ID, replacing any previous decision with the same ID.
func (r *ProjectRepositorySQLite) PutDecision(ctx context.Context, decision *project.Decision) error {
	if r.db == nil {
		return fmt.Errorf("project repository: database is not open")
	}
	if decision == nil {
		return fmt.Errorf("project repository: decision is nil")
	}
	if err := decision.Validate(); err != nil {
		return fmt.Errorf("project repository: %w", err)
	}

	payload, err := json.Marshal(decision)
	if err != nil {
		return fmt.Errorf("project repository: marshal decision %q: %w", decision.ID, err)
	}

	query := `
INSERT INTO project_decisions (id, category, stage, title, payload, updated_at, importance, access_count, last_accessed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	category = excluded.category,
	stage = excluded.stage,
	title = excluded.title,
	payload = excluded.payload,
	updated_at = excluded.updated_at,
	importance = excluded.importance,
	access_count = excluded.access_count,
	last_accessed_at = excluded.last_accessed_at;
`
	stage := string(decision.Stage)
	_, err = r.db.ExecContext(ctx, query, decision.ID, string(decision.Category), stage, decision.Title, string(payload), time.Now().UTC(), *decision.Importance, decision.AccessCount, decision.LastAccessedAt)
	if err != nil {
		return fmt.Errorf("project repository: put decision %q: %w", decision.ID, err)
	}
	return nil
}

// PutInspection stores the latest repository inspection for this workspace.
func (r *ProjectRepositorySQLite) PutInspection(ctx context.Context, inspection *project.Inspection) error {
	if r.db == nil {
		return fmt.Errorf("project repository: database is not open")
	}
	if inspection == nil {
		return fmt.Errorf("project repository: inspection is nil")
	}
	if err := inspection.Validate(); err != nil {
		return fmt.Errorf("project repository: %w", err)
	}
	payload, err := json.Marshal(inspection)
	if err != nil {
		return fmt.Errorf("project repository: marshal inspection: %w", err)
	}
	_, err = r.db.ExecContext(ctx, `
INSERT INTO project_inspection (id, root, payload, updated_at)
VALUES (?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
root = excluded.root,
payload = excluded.payload,
updated_at = excluded.updated_at;`, inspectionKey, inspection.Root, string(payload), time.Now().UTC())
	if err != nil {
		return fmt.Errorf("project repository: put inspection: %w", err)
	}
	return nil
}

// GetInspection returns the latest repository inspection, or nil when none is stored.
func (r *ProjectRepositorySQLite) GetInspection(ctx context.Context) (*project.Inspection, error) {
	if r.db == nil {
		return nil, fmt.Errorf("project repository: database is not open")
	}
	var payload string
	if err := r.db.QueryRowContext(ctx, `SELECT payload FROM project_inspection WHERE id = ?`, inspectionKey).Scan(&payload); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("project repository: get inspection: %w", err)
	}
	var inspection project.Inspection
	if err := json.Unmarshal([]byte(payload), &inspection); err != nil {
		return nil, fmt.Errorf("project repository: unmarshal inspection: %w", err)
	}
	if err := inspection.Validate(); err != nil {
		return nil, fmt.Errorf("project repository: invalid stored inspection: %w", err)
	}
	return &inspection, nil
}

// SupersedeDecisions atomically inserts the successor and updates the previous
// record's state/link. A failed write leaves both rows unchanged.
func (r *ProjectRepositorySQLite) SupersedeDecisions(ctx context.Context, previous, replacement *project.Decision) error {
	if r.db == nil {
		return fmt.Errorf("project repository: database is not open")
	}
	if previous == nil || replacement == nil || previous.ID == replacement.ID || previous.SupersededBy != replacement.ID || previous.State != project.MemoryStateSuperseded {
		return fmt.Errorf("project repository: invalid supersession link")
	}
	if err := previous.Validate(); err != nil {
		return fmt.Errorf("project repository: previous decision: %w", err)
	}
	if err := replacement.Validate(); err != nil {
		return fmt.Errorf("project repository: replacement decision: %w", err)
	}
	previousPayload, err := json.Marshal(previous)
	if err != nil {
		return fmt.Errorf("project repository: marshal previous decision: %w", err)
	}
	replacementPayload, err := json.Marshal(replacement)
	if err != nil {
		return fmt.Errorf("project repository: marshal replacement decision: %w", err)
	}
	return r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var exists string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM project_decisions WHERE id = ?`, previous.ID).Scan(&exists); err != nil {
			return fmt.Errorf("project repository: superseded decision %q is missing: %w", previous.ID, err)
		}
		if err := tx.QueryRowContext(ctx, `SELECT id FROM project_decisions WHERE id = ?`, replacement.ID).Scan(&exists); err == nil {
			return fmt.Errorf("project repository: replacement id %q already exists", replacement.ID)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("project repository: check replacement id: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO project_decisions (id, category, stage, title, payload, updated_at, importance, access_count, last_accessed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);`, replacement.ID, string(replacement.Category), string(replacement.Stage), replacement.Title, string(replacementPayload), replacement.UpdatedAt, *replacement.Importance, replacement.AccessCount, replacement.LastAccessedAt); err != nil {
			return fmt.Errorf("project repository: insert replacement %q: %w", replacement.ID, err)
		}
		result, err := tx.ExecContext(ctx, `
UPDATE project_decisions SET category=?, stage=?, title=?, payload=?, updated_at=?, importance=?, access_count=?, last_accessed_at=?
WHERE id=?;`, string(previous.Category), string(previous.Stage), previous.Title, string(previousPayload), previous.UpdatedAt, *previous.Importance, previous.AccessCount, previous.LastAccessedAt, previous.ID)
		if err != nil {
			return fmt.Errorf("project repository: update superseded decision %q: %w", previous.ID, err)
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return fmt.Errorf("project repository: expected one superseded row update, got %d (err %v)", count, err)
		}
		return nil
	})
}

// GetDecision returns the decision stored under id. It returns (nil, nil) when there is no such decision.
func (r *ProjectRepositorySQLite) GetDecision(ctx context.Context, id string) (*project.Decision, error) {
	if r.db == nil {
		return nil, fmt.Errorf("project repository: database is not open")
	}
	if id == "" {
		return nil, fmt.Errorf("project repository: decision ID is required")
	}

	query := `SELECT payload FROM project_decisions WHERE id = ?;`
	var raw string
	err := r.db.QueryRowContext(ctx, query, id).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("project repository: get decision %q: %w", id, err)
	}

	var d project.Decision
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		return nil, fmt.Errorf("project repository: decode decision %q: %w", id, err)
	}
	return &d, nil
}

// ListDecisions returns every decision stored in the project, ordered by ID.
func (r *ProjectRepositorySQLite) ListDecisions(ctx context.Context) ([]project.Decision, error) {
	if r.db == nil {
		return nil, fmt.Errorf("project repository: database is not open")
	}

	query := `SELECT payload FROM project_decisions ORDER BY id ASC;`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("project repository: list decisions: %w", err)
	}
	defer rows.Close()

	var out []project.Decision
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("project repository: scan decision: %w", err)
		}
		var d project.Decision
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			return nil, fmt.Errorf("project repository: decode decision: %w", err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	project.SortStages(out)
	return out, nil
}

// ListStages returns the decisions that answer an onboarding stage, in the order the wizard asks the stages.
func (r *ProjectRepositorySQLite) ListStages(ctx context.Context) ([]project.Decision, error) {
	decisions, err := r.ListDecisions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]project.Decision, 0, len(project.Stages))
	for _, decision := range decisions {
		if decision.Stage != "" {
			out = append(out, decision)
		}
	}
	project.SortStages(out)
	return out, nil
}

// GetStage returns the decision that answers the given stage. It returns (nil, nil) when the stage has not been resolved yet.
func (r *ProjectRepositorySQLite) GetStage(ctx context.Context, stage project.Stage) (*project.Decision, error) {
	if r.db == nil {
		return nil, fmt.Errorf("project repository: database is not open")
	}
	key, err := project.StageKey(stage)
	if err != nil {
		return nil, err
	}
	return r.GetDecision(ctx, key)
}

// AppendWorkEntry appends an entry to the work log and returns the entry with the assigned sequence.
func (r *ProjectRepositorySQLite) AppendWorkEntry(ctx context.Context, entry *project.WorkLogEntry) (*project.WorkLogEntry, error) {
	if r.db == nil {
		return nil, fmt.Errorf("project repository: database is not open")
	}
	if entry == nil {
		return nil, fmt.Errorf("project repository: work log entry is nil")
	}
	if err := entry.Validate(); err != nil {
		return nil, fmt.Errorf("project repository: %w", err)
	}

	stored := *entry
	var assignedSeq uint64

	err := r.db.WithTx(ctx, func(tx *sql.Tx) error {
		var maxSeq sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT MAX(seq) FROM project_work_log;").Scan(&maxSeq); err != nil {
			return err
		}
		nextSeq := uint64(1)
		if maxSeq.Valid {
			nextSeq = uint64(maxSeq.Int64) + 1
		}
		stored.Seq = nextSeq
		assignedSeq = nextSeq

		payload, err := json.Marshal(&stored)
		if err != nil {
			return fmt.Errorf("project repository: marshal work log entry: %w", err)
		}

		insertQuery := `
INSERT INTO project_work_log (seq, id, kind, status, payload, created_at)
VALUES (?, ?, ?, ?, ?, ?);
`
		_, err = tx.ExecContext(ctx, insertQuery, nextSeq, stored.ID, string(stored.Kind), string(stored.Status), string(payload), time.Now().UTC())
		return err
	})

	if err != nil {
		return nil, fmt.Errorf("project repository: append work entry: %w", err)
	}

	stored.Seq = assignedSeq
	return &stored, nil
}

// LatestWorkEntries returns the most recent entries of the work log, newest first.
func (r *ProjectRepositorySQLite) LatestWorkEntries(ctx context.Context, kind project.WorkKind, limit int) ([]project.WorkLogEntry, error) {
	if r.db == nil {
		return nil, fmt.Errorf("project repository: database is not open")
	}

	var query string
	var args []any

	if kind == "" {
		if limit > 0 {
			query = `SELECT payload FROM project_work_log ORDER BY seq DESC LIMIT ?;`
			args = append(args, limit)
		} else {
			query = `SELECT payload FROM project_work_log ORDER BY seq DESC;`
		}
	} else {
		if limit > 0 {
			query = `SELECT payload FROM project_work_log WHERE kind = ? ORDER BY seq DESC LIMIT ?;`
			args = append(args, string(kind), limit)
		} else {
			query = `SELECT payload FROM project_work_log WHERE kind = ? ORDER BY seq DESC;`
			args = append(args, string(kind))
		}
	}

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("project repository: query work log: %w", err)
	}
	defer rows.Close()

	var out []project.WorkLogEntry
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("project repository: scan work log: %w", err)
		}
		var entry project.WorkLogEntry
		if err := json.Unmarshal([]byte(raw), &entry); err != nil {
			return nil, fmt.Errorf("project repository: decode work log: %w", err)
		}
		out = append(out, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return out, nil
}

// LatestOpenEntry returns the most recent entry of the given kind that is still open.
func (r *ProjectRepositorySQLite) LatestOpenEntry(ctx context.Context, kind project.WorkKind) (*project.WorkLogEntry, error) {
	if r.db == nil {
		return nil, fmt.Errorf("project repository: database is not open")
	}

	entries, err := r.LatestWorkEntries(ctx, kind, 0)
	if err != nil {
		return nil, err
	}

	for i := range entries {
		if entries[i].IsOpen() {
			return &entries[i], nil
		}
	}
	return nil, nil
}

// PutState stores the project state.
func (r *ProjectRepositorySQLite) PutState(ctx context.Context, state *project.ProjectState) error {
	if r.db == nil {
		return fmt.Errorf("project repository: database is not open")
	}
	if state == nil {
		return fmt.Errorf("project repository: state is nil")
	}
	if err := state.Validate(); err != nil {
		return fmt.Errorf("project repository: %w", err)
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("project repository: marshal project state: %w", err)
	}

	query := `
INSERT INTO project_state (id, payload, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	payload = excluded.payload,
	updated_at = excluded.updated_at;
`
	_, err = r.db.ExecContext(ctx, query, stateKey, string(payload), time.Now().UTC())
	if err != nil {
		return fmt.Errorf("project repository: put project state: %w", err)
	}
	return nil
}

// GetState returns the project state. It returns (nil, nil) when the project has no state yet.
func (r *ProjectRepositorySQLite) GetState(ctx context.Context) (*project.ProjectState, error) {
	if r.db == nil {
		return nil, fmt.Errorf("project repository: database is not open")
	}

	query := `SELECT payload FROM project_state WHERE id = ?;`
	var raw string
	err := r.db.QueryRowContext(ctx, query, stateKey).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("project repository: get project state: %w", err)
	}

	var s project.ProjectState
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return nil, fmt.Errorf("project repository: decode project state: %w", err)
	}
	return &s, nil
}
