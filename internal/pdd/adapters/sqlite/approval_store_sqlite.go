package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	platformsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

const approvalColumns = `id, lineage_id, proposal_kind, proposal_revision, task_slug, decision, feedback,
	idempotency_key, request_hash, state, task_revision, created_at, applied_at`

var errApprovalStoreNoDB = errors.New("approval store: sqlite db is nil")

// ApprovalStoreSQLite persists refinement approvals in the workspace database.
type ApprovalStoreSQLite struct{ db *platformsqlite.DB }

// NewApprovalStoreSQLite creates a SQLite-backed approval ledger.
func NewApprovalStoreSQLite(db *platformsqlite.DB) *ApprovalStoreSQLite {
	return &ApprovalStoreSQLite{db: db}
}

func (s *ApprovalStoreSQLite) Claim(ctx context.Context, req pdddomain.ApprovalRequest) (pdddomain.Approval, bool, error) {
	if s == nil || s.db == nil {
		return pdddomain.Approval{}, false, errApprovalStoreNoDB
	}
	normalized, err := req.Normalize()
	if err != nil {
		return pdddomain.Approval{}, false, err
	}
	hash, err := pdddomain.RequestHash(normalized)
	if err != nil {
		return pdddomain.Approval{}, false, err
	}
	// The id is derived from the key so a retry names the same row.
	sum := sha256.Sum256([]byte(normalized.IdempotencyKey))
	id := "ap_" + hex.EncodeToString(sum[:8])
	var out pdddomain.Approval
	var claimed bool
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO refinement_approvals
			(id, lineage_id, proposal_kind, proposal_revision, task_slug, decision, feedback, idempotency_key, request_hash, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING`,
			id, normalized.Proposal.LineageID, normalized.Proposal.Kind, normalized.Proposal.Revision,
			normalized.TaskSlug, normalized.Decision, normalized.Feedback, normalized.IdempotencyKey, hash, time.Now().UTC())
		if err != nil {
			return fmt.Errorf("approval store: claim %s: %w", normalized.Proposal, err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 1 {
			claimed = true
			out, err = getApproval(ctx, tx, "id = ?", id)
			return err
		}
		// A retry of the same key returns the stored row; a key reused for
		// another request or a revision already decided is a typed conflict.
		stored, err := getApproval(ctx, tx, "idempotency_key = ?", normalized.IdempotencyKey)
		switch {
		case err == nil && stored.RequestHash != hash:
			return &pdddomain.ApprovalConflictError{Proposal: stored.Proposal, Key: stored.IdempotencyKey, Reason: "idempotency key was used with a different request"}
		case err == nil:
			out = stored
			return nil
		case !errors.Is(err, pdddomain.ErrApprovalNotFound):
			return err
		}
		existing, err := getApproval(ctx, tx, "lineage_id = ? AND proposal_kind = ? AND proposal_revision = ?",
			normalized.Proposal.LineageID, normalized.Proposal.Kind, normalized.Proposal.Revision)
		if err != nil {
			return err
		}
		return &pdddomain.ApprovalConflictError{Proposal: existing.Proposal, Key: normalized.IdempotencyKey, Reason: "proposal revision already decided by " + existing.ID}
	})
	if err != nil {
		return pdddomain.Approval{}, false, err
	}
	return out, claimed, nil
}

func (s *ApprovalStoreSQLite) GetByProposal(ctx context.Context, ref pdddomain.ProposalRef) (pdddomain.Approval, error) {
	if s == nil || s.db == nil {
		return pdddomain.Approval{}, errApprovalStoreNoDB
	}
	if err := ref.Validate(); err != nil {
		return pdddomain.Approval{}, err
	}
	return getApproval(ctx, s.db, "lineage_id = ? AND proposal_kind = ? AND proposal_revision = ?",
		ref.LineageID, ref.Kind, ref.Revision)
}

func (s *ApprovalStoreSQLite) List(ctx context.Context, taskSlug string, state pdddomain.ApprovalState) ([]pdddomain.Approval, error) {
	if s == nil || s.db == nil {
		return nil, errApprovalStoreNoDB
	}
	query := `SELECT ` + approvalColumns + ` FROM refinement_approvals`
	var conditions []string
	var args []any
	if slug := strings.TrimSpace(taskSlug); slug != "" {
		conditions = append(conditions, "task_slug = ?")
		args = append(args, slug)
	}
	if state != "" {
		if state != pdddomain.ApprovalPending && state != pdddomain.ApprovalApplied {
			return nil, fmt.Errorf("approval store: invalid state %q (want pending or applied)", state)
		}
		conditions = append(conditions, "state = ?")
		args = append(args, state)
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY created_at DESC, id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("approval store: list approvals: %w", err)
	}
	defer rows.Close()
	out := []pdddomain.Approval{}
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return nil, fmt.Errorf("approval store: scan approval: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *ApprovalStoreSQLite) MarkApplied(ctx context.Context, id string, taskRevision int64) (pdddomain.Approval, error) {
	if s == nil || s.db == nil {
		return pdddomain.Approval{}, errApprovalStoreNoDB
	}
	var out pdddomain.Approval
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE refinement_approvals
			SET state = 'applied', task_revision = ?, applied_at = ?
			WHERE id = ? AND state = 'pending'`, taskRevision, time.Now().UTC(), id)
		if err != nil {
			return fmt.Errorf("approval store: mark %s applied: %w", id, err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		out, err = getApproval(ctx, tx, "id = ?", id)
		if err != nil {
			return err
		}
		if affected == 1 || (out.State == pdddomain.ApprovalApplied && out.TaskRevision == taskRevision) {
			return nil
		}
		return &pdddomain.ApprovalConflictError{Proposal: out.Proposal, Key: out.IdempotencyKey,
			Reason: fmt.Sprintf("approval already applied at task revision %d, not %d", out.TaskRevision, taskRevision)}
	})
	if err != nil {
		return pdddomain.Approval{}, err
	}
	return out, nil
}

type approvalQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getApproval(ctx context.Context, q approvalQuerier, where string, args ...any) (pdddomain.Approval, error) {
	a, err := scanApproval(q.QueryRowContext(ctx, `SELECT `+approvalColumns+` FROM refinement_approvals WHERE `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return pdddomain.Approval{}, pdddomain.ErrApprovalNotFound
	}
	if err != nil {
		return pdddomain.Approval{}, fmt.Errorf("approval store: read approval: %w", err)
	}
	return a, nil
}

func scanApproval(row rowScanner) (pdddomain.Approval, error) {
	var (
		a        pdddomain.Approval
		kind     pdddomain.ProposalKind
		decision pdddomain.ApprovalDecision
		state    pdddomain.ApprovalState
		applied  sql.NullTime
	)
	if err := row.Scan(&a.ID, &a.Proposal.LineageID, &kind, &a.Proposal.Revision, &a.TaskSlug, &decision,
		&a.Feedback, &a.IdempotencyKey, &a.RequestHash, &state, &a.TaskRevision, &a.CreatedAt, &applied); err != nil {
		return pdddomain.Approval{}, err
	}
	a.Proposal.Kind, a.Decision, a.State = kind, decision, state
	if applied.Valid {
		a.AppliedAt = &applied.Time
	}
	return a, nil
}
