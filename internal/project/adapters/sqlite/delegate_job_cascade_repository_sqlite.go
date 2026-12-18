package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var _ delegate_jobs.CascadeCancellationRepository = (*DelegateJobRepositorySQLite)(nil)

// cascadeDescendant is one Job of the reconstructed child tree.
type cascadeDescendant struct {
	ID    string
	Depth int
}

// RequestCascadeCancellation cancels the target first and then every
// dispatched descendant, breadth first. The target goes first so a parent
// waiting for a child batch can no longer approve or resume new children; the
// enumeration is repeated until a fixed point so a child dispatched while the
// cascade runs is still covered. Each Job keeps its own transaction, so a
// partial run leaves durable results and repeating the call recovers the rest.
// After the fixed point, the open approved batches of the cancelled members are
// sealed: external batches from their terminal Jobs, native batches host_owned.
func (r *DelegateJobRepositorySQLite) RequestCascadeCancellation(ctx context.Context, rootID, reason string) (delegate_jobs.CascadeCancellation, error) {
	rootID = strings.TrimSpace(rootID)
	if rootID == "" {
		return delegate_jobs.CascadeCancellation{}, fmt.Errorf("delegate_jobs: job id is required")
	}
	result := delegate_jobs.CascadeCancellation{RootID: rootID}
	seen := map[string]bool{rootID: true}
	root, err := r.cancelCascadeMember(ctx, rootID, 0, reason)
	if err != nil {
		return delegate_jobs.CascadeCancellation{}, err
	}
	if root.Changed {
		result.Changed++
	}
	result.Members = append(result.Members, root)
	for {
		descendants, err := r.listCascadeDescendants(ctx, rootID)
		if err != nil {
			return delegate_jobs.CascadeCancellation{}, err
		}
		dispatched := 0
		for _, descendant := range descendants {
			if seen[descendant.ID] {
				continue
			}
			seen[descendant.ID] = true
			dispatched++
			member, err := r.cancelCascadeMember(ctx, descendant.ID, descendant.Depth, reason)
			if err != nil {
				return delegate_jobs.CascadeCancellation{}, err
			}
			if member.Changed {
				result.Changed++
			}
			result.Members = append(result.Members, member)
		}
		if dispatched == 0 {
			batches, err := r.sealCascadeBatches(ctx, result.Members)
			if err != nil {
				return result, err
			}
			result.Batches = batches
			return result, nil
		}
	}
}

// cancelCascadeMember applies the shared per-Job cancellation CAS to one
// cascade member in its own transaction and commits only a real change.
func (r *DelegateJobRepositorySQLite) cancelCascadeMember(ctx context.Context, id string, depth int, reason string) (delegate_jobs.CascadeCancellationMember, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return delegate_jobs.CascadeCancellationMember{}, fmt.Errorf("delegate_jobs: begin cascade member: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	member, err := r.requestMemberCancellationTx(ctx, tx, id, reason)
	if err != nil {
		return delegate_jobs.CascadeCancellationMember{}, err
	}
	if member.Changed {
		if err := tx.Commit(); err != nil {
			return delegate_jobs.CascadeCancellationMember{}, fmt.Errorf("delegate_jobs: commit cascade member: %w", err)
		}
	}
	return delegate_jobs.CascadeCancellationMember{GroupCancellationMember: member, Depth: depth}, nil
}

// listCascadeDescendants rebuilds the child tree from the existing durable
// relations: a batch decision points from a parent Job to the group that holds
// its dispatched children, and each child can own further batches. UNION drops
// repeated rows, and the depth bound stops a corrupted cycle from expanding
// forever; the result keeps the shortest depth and creation order per Job.
func (r *DelegateJobRepositorySQLite) listCascadeDescendants(ctx context.Context, rootID string) ([]cascadeDescendant, error) {
	rows, err := r.db.QueryContext(ctx, `
		WITH RECURSIVE descendants(id, depth) AS (
			SELECT j.id, 1
			FROM delegation_child_decisions d
			JOIN delegation_jobs j ON j.group_id = d.batch_id
			WHERE d.parent_job_id = ?
			UNION
			SELECT j.id, descendants.depth + 1
			FROM descendants
			JOIN delegation_child_decisions d ON d.parent_job_id = descendants.id
			JOIN delegation_jobs j ON j.group_id = d.batch_id
			WHERE descendants.depth < (SELECT COUNT(*) FROM delegation_jobs)
		)
		SELECT t.id, MIN(t.depth)
		FROM descendants t
		JOIN delegation_jobs j ON j.id = t.id
		GROUP BY t.id
		ORDER BY MIN(t.depth) ASC, j.seq ASC`, rootID)
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: list cascade descendants: %w", err)
	}
	defer rows.Close()
	var descendants []cascadeDescendant
	for rows.Next() {
		var descendant cascadeDescendant
		if err := rows.Scan(&descendant.ID, &descendant.Depth); err != nil {
			return nil, fmt.Errorf("delegate_jobs: scan cascade descendant: %w", err)
		}
		descendants = append(descendants, descendant)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delegate_jobs: iterate cascade descendants: %w", err)
	}
	return descendants, nil
}

// cascadeSealTerminal reports whether a dispatched child can no longer change
// state. A cancelling child is deliberately not terminal: its stop was only
// requested, so sealing now would invent a final state.
func cascadeSealTerminal(state project.DelegateJobState) bool {
	switch state {
	case project.DelegateJobDone, project.DelegateJobFailed, project.DelegateJobExpired,
		project.DelegateJobSkipped, project.DelegateJobCancelled:
		return true
	}
	return false
}

// cascadeMemberOwnsOpenBatch reports whether the cascade cancelled the member
// (or found it already cancelled or cancelling), so its open approved batches
// are the ones to seal.
func cascadeMemberOwnsOpenBatch(member delegate_jobs.CascadeCancellationMember) bool {
	switch member.Outcome {
	case delegate_jobs.GroupMemberCancelled, delegate_jobs.GroupMemberAlreadyCancelled,
		delegate_jobs.GroupMemberCancelling, delegate_jobs.GroupMemberAlreadyCancelling:
		return true
	}
	return member.State == project.DelegateJobCancelled || member.State == project.DelegateJobCancelling
}

// sealCascadeBatches seals the open approved batches owned by the cascade
// members. It runs only after the tree reached its fixed point: if the cascade
// stops early, the decisions are untouched and a repeat finishes the work.
func (r *DelegateJobRepositorySQLite) sealCascadeBatches(ctx context.Context, members []delegate_jobs.CascadeCancellationMember) ([]delegate_jobs.CascadeBatchSeal, error) {
	var seals []delegate_jobs.CascadeBatchSeal
	for _, member := range members {
		if !cascadeMemberOwnsOpenBatch(member) {
			continue
		}
		rows, err := r.db.QueryContext(ctx, `
			SELECT batch_id, mode FROM delegation_child_decisions
			WHERE parent_job_id = ? AND decision = 'approve' AND results_json IS NULL
			ORDER BY decided_at, batch_id`, member.JobID)
		if err != nil {
			return seals, fmt.Errorf("delegate_jobs: list open cascade batches of %s: %w", member.JobID, err)
		}
		type openBatch struct {
			id   string
			mode project.ChildBatchMode
		}
		var open []openBatch
		for rows.Next() {
			var batch openBatch
			var mode string
			if err := rows.Scan(&batch.id, &mode); err != nil {
				_ = rows.Close()
				return seals, fmt.Errorf("delegate_jobs: scan open cascade batch: %w", err)
			}
			batch.mode = project.ChildBatchMode(mode)
			open = append(open, batch)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return seals, fmt.Errorf("delegate_jobs: iterate open cascade batches: %w", err)
		}
		_ = rows.Close()
		for _, batch := range open {
			seal, err := r.sealCascadeBatch(ctx, batch.id, batch.mode)
			if err != nil {
				return seals, err
			}
			seals = append(seals, seal)
		}
	}
	return seals, nil
}

// sealCascadeBatch seals one batch while holding SQLite's write lock, so a
// concurrent dispatch either commits before the lock (and is read into the
// seal) or fails closed on the sealed batch instead of creating an orphan Job.
// The seal CAS keeps an existing seal: a concurrent writer's outcome wins.
func (r *DelegateJobRepositorySQLite) sealCascadeBatch(ctx context.Context, batch string, mode project.ChildBatchMode) (delegate_jobs.CascadeBatchSeal, error) {
	seal := delegate_jobs.CascadeBatchSeal{BatchID: batch, Mode: mode}
	err := r.immediateTx(ctx, func(conn *sql.Conn) error {
		var decision, storedMode string
		var stored sql.NullString
		err := conn.QueryRowContext(ctx, `
			SELECT decision, mode, results_json FROM delegation_child_decisions WHERE batch_id = ?`, batch).
			Scan(&decision, &storedMode, &stored)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("delegate_jobs: read cascade batch %s: %w", batch, err)
		}
		seal.Mode = project.ChildBatchMode(storedMode)
		if stored.Valid {
			results, err := project.UnmarshalChildBatchResults([]byte(stored.String))
			if err != nil {
				return fmt.Errorf("delegate_jobs: decode cascade batch %s: %w", batch, err)
			}
			seal.Sealed, seal.Outcome, seal.Units = true, results.Outcome, len(results.Units)
			return nil
		}
		if decision != "approve" {
			return nil
		}
		results := project.ChildBatchResults{
			Schema: project.ChildBatchResultsSchema, Units: []project.ChildBatchUnit{},
		}
		if seal.Mode == project.ChildBatchModeNative {
			// The host owns native units: Pandorx cannot stop them or observe a
			// per-unit state, so the seal says so instead of inventing a stop.
			results.Outcome = project.ChildBatchOutcomeHostOwned
		} else {
			units, pending, err := readCascadeBatchUnits(ctx, conn, batch)
			if err != nil {
				return err
			}
			if len(pending) > 0 {
				// A child whose stop is only requested is not final: leave the
				// batch open so a repeat can seal it after confirmation.
				seal.Pending = pending
				return nil
			}
			results.Outcome = project.ChildBatchOutcomeCancelled
			results.Units = units
		}
		if _, err := sealChildBatch(ctx, conn, batch, results); err != nil {
			if !errors.Is(err, delegate_jobs.ErrChildBatchSealed) {
				return err
			}
			// Another writer sealed it first; report its seal, never replace it.
			var existing sql.NullString
			if err := conn.QueryRowContext(ctx, `SELECT results_json FROM delegation_child_decisions WHERE batch_id = ?`, batch).Scan(&existing); err != nil {
				return fmt.Errorf("delegate_jobs: read existing cascade seal: %w", err)
			}
			if !existing.Valid {
				return err
			}
			sealed, decodeErr := project.UnmarshalChildBatchResults([]byte(existing.String))
			if decodeErr != nil {
				return fmt.Errorf("delegate_jobs: decode existing cascade seal: %w", decodeErr)
			}
			seal.Sealed, seal.Outcome, seal.Units = true, sealed.Outcome, len(sealed.Units)
			return nil
		}
		seal.Sealed, seal.Outcome, seal.Units = true, results.Outcome, len(results.Units)
		return nil
	})
	return seal, err
}

// readCascadeBatchUnits snapshots the dispatched children of a batch: terminal
// Jobs become sealed units and non-terminal ones are reported as pending.
func readCascadeBatchUnits(ctx context.Context, conn *sql.Conn, batch string) ([]project.ChildBatchUnit, []string, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT id, COALESCE(ticket_id, ''), role, COALESCE(lineage_id, ''), state,
			COALESCE(output, ''), COALESCE(error, '')
		FROM delegation_jobs WHERE group_id = ? ORDER BY seq`, batch)
	if err != nil {
		return nil, nil, fmt.Errorf("delegate_jobs: list cascade batch units of %s: %w", batch, err)
	}
	defer rows.Close()
	var units []project.ChildBatchUnit
	var pending []string
	for rows.Next() {
		var id, ticket, role, lineage, state, output, jobError string
		if err := rows.Scan(&id, &ticket, &role, &lineage, &state, &output, &jobError); err != nil {
			return nil, nil, fmt.Errorf("delegate_jobs: scan cascade batch unit: %w", err)
		}
		if !cascadeSealTerminal(project.DelegateJobState(state)) {
			pending = append(pending, id+"="+state)
			continue
		}
		if ticket == "" || role == "" {
			return nil, nil, fmt.Errorf("delegate_jobs: child %s of batch %s has no ticket or role to seal", id, batch)
		}
		if jobError != "" {
			output = jobError
		}
		units = append(units, project.ChildBatchUnit{
			Ticket: ticket, Role: role, Mode: project.ChildBatchModePandorx,
			JobID: id, LineageID: lineage, State: state, Output: output,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("delegate_jobs: iterate cascade batch units: %w", err)
	}
	return units, pending, nil
}
