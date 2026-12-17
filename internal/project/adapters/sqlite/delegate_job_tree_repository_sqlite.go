package sqlite

import (
	"context"
	"fmt"
	"strings"

	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var _ delegate_jobs.DelegationTreeRepository = (*DelegateJobRepositorySQLite)(nil)

// delegationTreeBound caps the recursive walk: no acyclic tree can be deeper
// than the number of Jobs, so exceeding it means a corrupted cycle.
const delegationTreeBound = `(SELECT COUNT(*) FROM delegation_jobs)`

// Descendants reconstructs the subtree below jobID in one recursive walk.
// Jobs are authoritative for live state: a sealed ledger entry is reconciled
// per unit and a dispatched Job without one is appended as a pandorx unit.
func (r *DelegateJobRepositorySQLite) Descendants(ctx context.Context, jobID string) (delegate_jobs.DelegationTree, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return delegate_jobs.DelegationTree{}, fmt.Errorf("delegate_jobs: job id is required")
	}
	rows, err := r.db.QueryContext(ctx, `
		WITH RECURSIVE tree(id, depth) AS (
			SELECT id, 0 FROM delegation_jobs WHERE id = ?
			UNION
			SELECT j.id, tree.depth + 1
			FROM tree
			JOIN delegation_child_decisions d ON d.parent_job_id = tree.id
			JOIN delegation_jobs j ON j.group_id = d.batch_id
			WHERE tree.depth < `+delegationTreeBound+`
		)
		SELECT 'job', j.id, COALESCE(j.group_id, ''), t.depth, j.state, j.role, COALESCE(j.ticket_id, ''), '', '', ''
		FROM tree t JOIN delegation_jobs j ON j.id = t.id
		UNION ALL
		SELECT 'batch', d.batch_id, d.parent_job_id, t.depth, '', '', '', d.decision, d.mode, COALESCE(d.results_json, '')
		FROM tree t JOIN delegation_child_decisions d ON d.parent_job_id = t.id
		ORDER BY 4 ASC, 1 ASC`, jobID)
	if err != nil {
		return delegate_jobs.DelegationTree{}, fmt.Errorf("delegate_jobs: list delegation tree: %w", err)
	}
	defer rows.Close()
	var tree delegate_jobs.DelegationTree
	seenNodes := make(map[string]bool)
	seenBatches := make(map[string]int)
	for rows.Next() {
		var kind, id, ref, state, role, ticket, decision, mode, results string
		var depth int
		if err := rows.Scan(&kind, &id, &ref, &depth, &state, &role, &ticket, &decision, &mode, &results); err != nil {
			return delegate_jobs.DelegationTree{}, fmt.Errorf("delegate_jobs: scan delegation tree: %w", err)
		}
		if kind == "job" {
			if seenNodes[id] {
				tree.Truncated = true
				continue
			}
			seenNodes[id] = true
			tree.Nodes = append(tree.Nodes, delegate_jobs.DelegationTreeNode{
				JobID: id, BatchID: ref, Depth: depth, State: state, Role: role, Ticket: ticket,
			})
			continue
		}
		if _, known := seenBatches[id]; known {
			continue
		}
		batch := delegate_jobs.DelegationTreeBatch{
			BatchID: id, ParentJobID: ref, Decision: decision, Mode: project.ChildBatchMode(mode),
			Units: []delegate_jobs.DelegationTreeUnit{},
		}
		if results != "" {
			sealed, err := project.UnmarshalChildBatchResults([]byte(results))
			if err != nil {
				return delegate_jobs.DelegationTree{}, fmt.Errorf("delegate_jobs: decode tree batch %q results: %w", id, err)
			}
			batch.Sealed, batch.Outcome = true, sealed.Outcome
			for _, unit := range sealed.Units {
				batch.Units = append(batch.Units, delegate_jobs.DelegationTreeUnit{
					Ticket: unit.Ticket, Role: unit.Role, Mode: unit.Mode, JobID: unit.JobID,
					AgentID: unit.AgentID, State: unit.State,
				})
			}
		}
		seenBatches[id] = len(tree.Batches)
		tree.Batches = append(tree.Batches, batch)
	}
	if err := rows.Err(); err != nil {
		return delegate_jobs.DelegationTree{}, fmt.Errorf("delegate_jobs: iterate delegation tree: %w", err)
	}
	if len(tree.Nodes) == 0 {
		return delegate_jobs.DelegationTree{}, delegate_jobs.ErrNotFound
	}
	for _, node := range tree.Nodes[1:] {
		index, known := seenBatches[node.BatchID]
		if !known {
			continue // a group added outside a batch decision
		}
		batch := &tree.Batches[index]
		matched := false
		for unit := range batch.Units {
			if batch.Units[unit].JobID == node.JobID {
				batch.Units[unit].State = node.State
				matched = true
				break
			}
		}
		if !matched {
			batch.Units = append(batch.Units, delegate_jobs.DelegationTreeUnit{
				Ticket: node.Ticket, Role: node.Role, Mode: project.ChildBatchModePandorx,
				JobID: node.JobID, State: node.State,
			})
		}
	}
	return tree, nil
}

// Ancestors walks the batch edges above jobID; the target itself is not
// reported and an unknown Job has none.
func (r *DelegateJobRepositorySQLite) Ancestors(ctx context.Context, jobID string) ([]delegate_jobs.DelegationTreeAncestor, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return nil, fmt.Errorf("delegate_jobs: job id is required")
	}
	rows, err := r.db.QueryContext(ctx, `
		WITH RECURSIVE chain(id, depth) AS (
			SELECT id, 0 FROM delegation_jobs WHERE id = ?
			UNION
			SELECT d.parent_job_id, chain.depth + 1
			FROM chain
			JOIN delegation_jobs j ON j.id = chain.id
			JOIN delegation_child_decisions d ON d.batch_id = j.group_id
			WHERE chain.depth < `+delegationTreeBound+`
		)
		SELECT id, MIN(depth) FROM chain GROUP BY id ORDER BY MIN(depth) ASC`, jobID)
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: list ancestors: %w", err)
	}
	defer rows.Close()
	var ancestors []delegate_jobs.DelegationTreeAncestor
	for rows.Next() {
		var ancestor delegate_jobs.DelegationTreeAncestor
		if err := rows.Scan(&ancestor.JobID, &ancestor.Depth); err != nil {
			return nil, fmt.Errorf("delegate_jobs: scan ancestor: %w", err)
		}
		if ancestor.JobID == jobID && ancestor.Depth == 0 {
			continue
		}
		ancestors = append(ancestors, ancestor)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delegate_jobs: iterate ancestors: %w", err)
	}
	return ancestors, nil
}

// Depth is the deepest batch edge above jobID, so a corrupted cycle reports a
// bounded depth instead of looping.
func (r *DelegateJobRepositorySQLite) Depth(ctx context.Context, jobID string) (int, error) {
	ancestors, err := r.Ancestors(ctx, jobID)
	if err != nil || len(ancestors) == 0 {
		return 0, err
	}
	return ancestors[len(ancestors)-1].Depth, nil
}
