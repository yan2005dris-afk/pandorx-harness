package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	orchestration "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var _ delegate_jobs.StatsReader = (*DelegateJobRepositorySQLite)(nil)

// ReadJobStats projects one Job's metrics from durable rows. It is read-only
// and never copies execution content (task, output, error text) into the
// report.
func (r *DelegateJobRepositorySQLite) ReadJobStats(ctx context.Context, jobID string) (delegate_jobs.JobStats, error) {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return delegate_jobs.JobStats{}, fmt.Errorf("delegate_jobs: job id is required")
	}
	job, err := r.Get(ctx, jobID)
	if err != nil {
		return delegate_jobs.JobStats{}, err
	}
	attempts, err := r.ListAttempts(ctx, jobID)
	if err != nil {
		return delegate_jobs.JobStats{}, err
	}
	events, err := r.statsEvents(ctx, jobID)
	if err != nil {
		return delegate_jobs.JobStats{}, err
	}
	var children int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM delegation_jobs j
		JOIN delegation_child_decisions d ON d.batch_id = j.group_id
		WHERE d.parent_job_id = ?`, jobID).Scan(&children); err != nil {
		return delegate_jobs.JobStats{}, fmt.Errorf("delegate_jobs: count child jobs: %w", err)
	}
	corrections, err := r.statsCorrections(ctx, job, attempts)
	if err != nil {
		return delegate_jobs.JobStats{}, err
	}
	steps, err := r.statsSteps(ctx, job)
	if err != nil {
		return delegate_jobs.JobStats{}, err
	}
	return delegate_jobs.ProjectJobStats(delegate_jobs.StatsInput{
		Job: *job, Attempts: attempts, Events: events, Steps: steps, ChildJobs: children,
		Corrections: corrections, AsOf: time.Now().UTC(),
	}), nil
}

// statsSteps reads the sealed steps of the Job's lineage set (the Job's own
// lineage and every attempt's) and keeps only the usage fields. A payload that
// does not decode is skipped: its usage is unknown, never zero.
func (r *DelegateJobRepositorySQLite) statsSteps(ctx context.Context, job *project.DelegateJob) ([]delegate_jobs.StepUsage, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT step_id, sealed_at, payload FROM step_records
		WHERE lineage_id IN (
			SELECT lineage_id FROM delegation_jobs WHERE id = ? AND lineage_id IS NOT NULL
			UNION SELECT lineage_id FROM delegation_attempts WHERE job_id = ? AND lineage_id IS NOT NULL)
		ORDER BY lineage_id, sequence`, job.ID, job.ID)
	if err != nil {
		return nil, fmt.Errorf("delegate_jobs: list job steps: %w", err)
	}
	defer rows.Close()
	var steps []delegate_jobs.StepUsage
	for rows.Next() {
		var stepID, payload string
		var sealedAt time.Time
		if err := rows.Scan(&stepID, &sealedAt, &payload); err != nil {
			return nil, fmt.Errorf("delegate_jobs: scan job step: %w", err)
		}
		var record orchestration.StepRecord
		if err := json.Unmarshal([]byte(payload), &record); err != nil {
			continue
		}
		steps = append(steps, delegate_jobs.StepUsage{
			StepID: stepID, SealedAt: sealedAt,
			TokensIn: record.TokensIn, TokensOut: record.TokensOut, CostUSD: record.CostUSD,
			TokensInMeasured: record.TokensInMeasured, TokensOutMeasured: record.TokensOutMeasured,
			CostMeasured: record.CostMeasured, EstimatedTokens: record.EstimatedTokens,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("delegate_jobs: iterate job steps: %w", err)
	}
	return steps, nil
}

// statsEvents pages the Job journal by cursor so a long history is complete.
func (r *DelegateJobRepositorySQLite) statsEvents(ctx context.Context, jobID string) ([]project.DelegateJobEvent, error) {
	const page = 1000
	var events []project.DelegateJobEvent
	var after int64
	for {
		batch, err := r.ListJobEvents(ctx, jobID, after, page)
		if err != nil {
			return nil, err
		}
		events = append(events, batch...)
		if len(batch) < page {
			return events, nil
		}
		after = batch[len(batch)-1].Cursor
	}
}

func (r *DelegateJobRepositorySQLite) statsCorrections(ctx context.Context, job *project.DelegateJob, attempts []project.DelegateAttempt) (delegate_jobs.IntMetric, error) {
	hasLineage := job.LineageID != ""
	for _, attempt := range attempts {
		hasLineage = hasLineage || attempt.LineageID != ""
	}
	if !hasLineage {
		return delegate_jobs.IntMetric{}, nil
	}
	var corrections int64
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM step_records WHERE kind = 'correction' AND lineage_id IN (
		SELECT lineage_id FROM delegation_jobs WHERE id = ? AND lineage_id IS NOT NULL
		UNION SELECT lineage_id FROM delegation_attempts WHERE job_id = ? AND lineage_id IS NOT NULL)`,
		job.ID, job.ID).Scan(&corrections); err != nil {
		return delegate_jobs.IntMetric{}, fmt.Errorf("delegate_jobs: count corrections: %w", err)
	}
	return delegate_jobs.KnownInt(corrections), nil
}
