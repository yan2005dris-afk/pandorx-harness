package sqlite

import (
	"context"
	"fmt"
	"time"
)

// PruneReport counts the durable rows a prune removed, or would remove in a
// dry run. Both modes evaluate the same predicate, so the counts are measured.
type PruneReport struct {
	Before   time.Time `json:"before"`
	Applied  bool      `json:"applied"`
	Jobs     int64     `json:"jobs"`
	Attempts int64     `json:"attempts"`
	Events   int64     `json:"events"`
}

// pruneTerminalStates is the set of Job states whose history is prunable.
const pruneTerminalStates = `'done','failed','cancelled','skipped','expired'`

// pruneJobPredicate selects Jobs whose whole durable history is older than
// the cutoff. A Job is never pruned while it is open, while it is a group
// ledger row, while it is the parent of a child batch (the sealed ledger is
// the tree's source of truth, ADR 0035), or while its group is open.
//
// Timestamps are stored as Go time text ("YYYY-MM-DD HH:MM:SS… +0000 UTC") or
// SQLite text ("YYYY-MM-DD HH:MM:SS"), both UTC, so the first 19 characters
// are compared; SQLite's date functions cannot parse the Go format.
const pruneJobPredicate = `j.state IN (` + pruneTerminalStates + `)
	AND substr(j.created_at, 1, 19) < ?
	AND (j.finished_at IS NULL OR substr(j.finished_at, 1, 19) < ?)
	AND NOT EXISTS (SELECT 1 FROM delegation_group_events e
		WHERE e.job_id = j.id AND substr(e.created_at, 1, 19) >= ?)
	AND NOT EXISTS (SELECT 1 FROM delegation_job_groups g WHERE g.id = j.id)
	AND NOT EXISTS (SELECT 1 FROM delegation_child_decisions d WHERE d.parent_job_id = j.id)
	AND (j.group_id IS NULL OR (
		NOT EXISTS (SELECT 1 FROM delegation_jobs m
			WHERE m.group_id = j.group_id AND m.state NOT IN (` + pruneTerminalStates + `))
		AND NOT EXISTS (SELECT 1 FROM delegation_child_decisions d
			WHERE d.batch_id = j.group_id AND d.results_json IS NULL)))`

// PruneJobs reports (apply=false) or deletes in one transaction the journal
// rows, attempts and Job rows selected by pruneJobPredicate. Attempts are
// deleted explicitly instead of relying on the cascade so the count is
// measured and the operation does not depend on the foreign_keys pragma.
func (r *DelegateJobRepositorySQLite) PruneJobs(ctx context.Context, before time.Time, apply bool) (PruneReport, error) {
	if before.IsZero() {
		return PruneReport{}, fmt.Errorf("delegate_jobs: prune cutoff is required")
	}
	cutoff := before.UTC().Format("2006-01-02 15:04:05")
	report := PruneReport{Before: before.UTC(), Applied: apply}
	if !apply {
		for _, count := range []struct {
			query string
			dest  *int64
		}{
			{`SELECT COUNT(*) FROM delegation_group_events WHERE job_id IN (SELECT j.id FROM delegation_jobs j WHERE ` + pruneJobPredicate + `)`, &report.Events},
			{`SELECT COUNT(*) FROM delegation_attempts WHERE job_id IN (SELECT j.id FROM delegation_jobs j WHERE ` + pruneJobPredicate + `)`, &report.Attempts},
			{`SELECT COUNT(*) FROM delegation_jobs j WHERE ` + pruneJobPredicate, &report.Jobs},
		} {
			if err := r.db.QueryRowContext(ctx, count.query, cutoff, cutoff, cutoff).Scan(count.dest); err != nil {
				return PruneReport{}, fmt.Errorf("delegate_jobs: count prunable history: %w", err)
			}
		}
		return report, nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return PruneReport{}, fmt.Errorf("delegate_jobs: begin prune: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The first statement is a write, so the transaction takes the write lock
	// before reading: a concurrent claim cannot slip between selection and
	// deletion. Every statement re-evaluates the same predicate, which stays
	// stable because only events older than the cutoff are removed.
	for _, step := range []struct {
		query string
		dest  *int64
	}{
		{`DELETE FROM delegation_group_events WHERE job_id IN (SELECT j.id FROM delegation_jobs j WHERE ` + pruneJobPredicate + `)`, &report.Events},
		{`DELETE FROM delegation_attempts WHERE job_id IN (SELECT j.id FROM delegation_jobs j WHERE ` + pruneJobPredicate + `)`, &report.Attempts},
		{`DELETE FROM delegation_jobs AS j WHERE ` + pruneJobPredicate, &report.Jobs},
	} {
		res, err := tx.ExecContext(ctx, step.query, cutoff, cutoff, cutoff)
		if err != nil {
			return PruneReport{}, fmt.Errorf("delegate_jobs: prune history: %w", err)
		}
		if *step.dest, err = res.RowsAffected(); err != nil {
			return PruneReport{}, fmt.Errorf("delegate_jobs: count pruned history: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return PruneReport{}, fmt.Errorf("delegate_jobs: commit prune: %w", err)
	}
	return report, nil
}
