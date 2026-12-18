package main

import (
	"context"
	"errors"
	"fmt"

	pddsqlite "github.com/yan2005dris-afk/pandorx/internal/pdd/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/board"
	"github.com/yan2005dris-afk/pandorx/internal/pdd/app/pdd_doctor"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

// runFindings is R7: the run, the Job it dispatched and the task revision it
// froze must agree. It is read-only, never migrates the database and is never
// auto-fixed: every finding needs a human decision.
func runFindings(ctx context.Context, rootDir string) ([]pdd_doctor.Finding, error) {
	db, err := openRunReadDB(ctx, rootDir)
	if err != nil || db == nil {
		return nil, err
	}
	defer db.Close()

	runs := projectsqlite.NewExecutionRunRepositorySQLite(db.DB)
	jobs := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
	mirror := pddsqlite.NewBoardStoreSQLite(db)
	ledger := pddsqlite.NewApprovalStoreSQLite(db)

	all, err := runs.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	applied, err := ledger.List(ctx, "", pdddomain.ApprovalApplied)
	if err != nil {
		return nil, err
	}

	var findings []pdd_doctor.Finding
	add := func(path, detail string) {
		findings = append(findings, pdd_doctor.Finding{
			Rule: pdd_doctor.R7, Path: path, Suggestion: pdd_doctor.SuggestionReviewManually, Detail: detail,
		})
	}

	// An applied approval that authorized no run: either the run was lost or
	// the approval was never meant to execute anything.
	for _, approval := range applied {
		if approval.Decision != pdddomain.DecisionApprove {
			continue
		}
		if _, err := runs.GetByApproval(ctx, approval.ID); errors.Is(err, delegate_jobs.ErrRunNotFound) {
			add("sqlite:refinement_approvals/"+approval.ID, fmt.Sprintf(
				"approval %s for %s is applied but no run consumed it; authorize the run or record why the revision did not run", approval.ID, approval.TaskSlug))
		} else if err != nil {
			return nil, err
		}
	}

	for _, run := range all {
		path := "sqlite:execution_runs/" + run.ID
		var job *project.DelegateJob
		if run.References.JobID != "" {
			job, err = jobs.Get(ctx, run.References.JobID)
			if err != nil && !errors.Is(err, delegate_jobs.ErrNotFound) {
				return nil, err
			}
		}
		switch {
		// Only authorized is expected to be unbound after a crash.
		case !run.State.Terminal() && run.State != project.RunStateAuthorized && job == nil:
			add(path, fmt.Sprintf("run is %s without a job; a dispatched run has an enqueued and bound job", run.State))
		// A closed run whose Job is still live contradicts the projection.
		case run.State.Terminal() && job != nil && jobIsLive(job.State):
			add(path, fmt.Sprintf("run is terminal (%s) but its job %s is still %s", run.State, job.ID, job.State))
		}
		// The run executes the revision it froze; a newer task revision is
		// expected, but a run claiming a revision the task never had is not.
		current, known, err := currentTaskRevision(ctx, rootDir, mirror, run.Task.Slug)
		if err != nil {
			return nil, err
		}
		if known && current != run.Task.Revision {
			add(path, fmt.Sprintf("run froze revision %d of %s but the task is at revision %d; the run keeps executing the frozen one", run.Task.Revision, run.Task.Slug, current))
		}
	}
	return findings, nil
}

// currentTaskRevision reads the live revision of a task: the SQLite mirror
// first, the living document when there is no mirror row. It reports false when
// neither exists, so R7 never invents a drift.
func currentTaskRevision(ctx context.Context, rootDir string, mirror *pddsqlite.BoardStoreSQLite, slug string) (int64, bool, error) {
	task, err := mirror.GetTaskBySlug(ctx, slug)
	switch {
	case err == nil:
		return task.Revision, true, nil
	case !errors.Is(err, board.ErrTaskNotFound):
		return 0, false, err
	}
	_, document, found, err := board.FindLivingDocument(rootDir, slug)
	if err != nil || !found {
		return 0, false, err
	}
	revision, err := pdddomain.DocumentRevision(document)
	if err != nil {
		return 0, false, fmt.Errorf("task %s: %w", slug, err)
	}
	return revision, true, nil
}

// jobIsLive reports whether a Job can still change. Only its closed states
// stop it: waiting for a human is still live.
func jobIsLive(state string) bool {
	switch project.DelegateJobState(state) {
	case project.DelegateJobDone, project.DelegateJobFailed, project.DelegateJobExpired,
		project.DelegateJobSkipped, project.DelegateJobCancelled:
		return false
	}
	return true
}
