package sqlite

import (
	"context"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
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
