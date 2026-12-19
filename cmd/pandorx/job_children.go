package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	orchdelegation "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation"
	orchprocess "github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/process"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate"
	projectsqlite "github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
	sdomain "github.com/yan2005dris-afk/pandorx/internal/shared/domain"
	platsqlite "github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite"
)

func newJobChildrenCmd() *cobra.Command {
	var workspaceFlag, approval, rejection, resume, nativeResults, abandon, status string
	var maxQueued int
	cmd := &cobra.Command{
		Use:   "children <parent-job-id>",
		Short: "Inspect, authorize, repair, or abandon a proposed child batch",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireParentOrchestrator("job children"); err != nil {
				return err
			}
			if nativeResults != "" && resume == "" {
				return fmt.Errorf("--native-results requires --resume")
			}
			ctx := cmd.Context()
			workspace, err := resolveJobWorkspace(workspaceFlag)
			if err != nil {
				return err
			}
			dbPath := workerDBPath(workspace)
			db, err := platsqlite.Open(dbPath, platsqlite.ScopeWorkspace)
			if err != nil {
				return err
			}
			defer db.Close()
			repo := projectsqlite.NewDelegateJobRepositorySQLite(db.DB)
			if status != "" {
				// Status is keyed by the batch, not by the parent's current
				// proposal: it must work after the parent was resumed.
				inspection, err := childBatchStatus(ctx, repo, args[0], status)
				if err != nil {
					return err
				}
				return writeJSON(cmd, inspection)
			}
			parent, err := repo.Get(ctx, args[0])
			if err != nil {
				return err
			}
			if parent.State != string(project.DelegateJobNeedsInput) {
				return fmt.Errorf("parent job %q is %s; expected needs_input", parent.ID, parent.State)
			}
			proposal, batch, err := parent.ChildProposal()
			if err != nil {
				return err
			}
			for _, supplied := range []string{approval, rejection, resume, abandon} {
				if supplied != "" && supplied != batch {
					return fmt.Errorf("batch ID does not match the parent's current proposal")
				}
			}
			runner := orchprocess.NewWorkerSpawnerExec(workspace, dbPath)
			switch {
			case rejection != "":
				if err := repo.DecideChildBatch(ctx, parent, batch, "reject"); err != nil {
					return err
				}
				if err := repo.ResumeChildCheckpoint(ctx, parent, "Child delegation batch "+batch+" was rejected. Report the blocker or propose an adjusted batch."); err != nil {
					return err
				}
				_, err := runner.EnsureRunner(ctx, 1)
				return err
			case abandon != "":
				return abandonChildBatch(ctx, cmd, repo, runner, parent, batch)
			case resume != "":
				if err := repo.CheckChildBatchDecision(ctx, batch, "approve"); err != nil {
					return err
				}
				var results project.ChildBatchResults
				if proposal.Mode == "native" {
					results, err = readNativeChildResults(nativeResults, proposal)
				} else {
					results, err = sealedChildResults(repo, cmd, batch, len(proposal.Units))
				}
				if err != nil {
					return err
				}
				payload, err := repo.SealChildBatch(ctx, batch, results)
				if err != nil {
					return err
				}
				if err := repo.ResumeChildCheckpoint(ctx, parent, "Authorized child batch "+batch+" results: "+payload); err != nil {
					return err
				}
				_, err = runner.EnsureRunner(ctx, 1)
				return err
			case approval != "":
				// Admission is decided before any mutation: a batch over a limit leaves no row behind and the parent stays needs_input for --reject.
				limits, _, err := delegationLimits(ctx, workspace)
				if err != nil {
					return err
				}
				admission, err := measureChildBatchAdmission(ctx, repo, parent, proposal, batch, maxQueued)
				if err != nil {
					return err
				}
				if err := delegate.ValidateChildBatch(parent, proposal, limits, admission); err != nil {
					return err
				}
				parentUsage := sdomain.ExecutionUsage{}
				if !parent.ExecutionBudget().IsZero() {
					stats, err := delegate_jobs.NewService(repo).ReadJobStats(ctx, parent.ID)
					if err != nil {
						return fmt.Errorf("read the execution ledger of %s: %w", parent.ID, err)
					}
					parentUsage = stats.Usage.ExecutionUsage()
				}
				// Zero means "disabled", so an exhausted limit cannot be
				// inherited: the batch is refused before any mutation rather
				// than dispatching children with an unlimited budget.
				if parent.ExecutionBudget().Exhausted(parentUsage) {
					return fmt.Errorf("parent job %s has no execution budget left (%s); no child batch can run",
						parent.ID, sdomain.NewExecutionReport(parent.ExecutionBudget(), parentUsage).Text())
				}
				if err := repo.DecideChildBatch(ctx, parent, batch, "approve"); err != nil {
					return err
				}
				if proposal.Mode == "native" {
					return writeJSON(cmd, map[string]any{"batch_id": batch, "parent_job_id": parent.ID, "proposal": proposal, "state": "approved_for_native_host"})
				}
				// A cascade may have sealed the batch between the decision and
				// dispatch: stop here instead of creating children in a sealed
				// batch. Enqueue repeats the check atomically for the race.
				if ledger, err := repo.GetChildBatch(ctx, batch); err == nil && ledger.Results != nil {
					return fmt.Errorf("child batch %s was sealed (%s) before dispatch; no child was enqueued", batch, ledger.Results.Outcome)
				} else if err != nil && !errors.Is(err, delegate_jobs.ErrChildBatchNotFound) {
					return err
				}
				cfg, closeConfig, err := commandDelegationConfig(cmd, workspace, "pandorx job children")
				if err != nil {
					return err
				}
				defer closeConfig()
				cfg.MaxQueued = maxQueued
				cfg.Runner = runner
				service := orchdelegation.DelegationService(cfg)
				results := make([]delegate.Result, 0, len(proposal.Units))
				for index, unit := range proposal.Units {
					// The child is derived from the parent, never from defaults:
					// it cannot gain skills, capabilities, priority, attempts,
					// review, PR authorization or budget that the parent lacks.
					request := delegate.InheritChildRequest(parent, unit, parent.BudgetLines)
					request.ExecutionBudget = request.ExecutionBudget.MostRestrictive(
						delegate.RemainingChildBudget(parent, parentUsage))
					request.GroupID = batch
					request.IdempotencyKey = fmt.Sprintf("%s-%d", batch, index+1)
					result, err := service.Execute(ctx, request)
					if err != nil {
						return fmt.Errorf("enqueue child %d of %s: %w", index+1, batch, err)
					}
					results = append(results, result)
				}
				return writeJSON(cmd, map[string]any{"batch_id": batch, "parent_job_id": parent.ID, "jobs": results})
			default:
				inspection, err := inspectChildBatch(cmd.Context(), repo, batch, proposal)
				if err != nil {
					return err
				}
				inspection["batch_id"] = batch
				inspection["parent_job_id"] = parent.ID
				inspection["parent_lineage_id"] = parent.LineageID
				inspection["max_concurrency"] = len(proposal.Units)
				inspection["proposal"] = proposal
				limits, source, err := delegationLimits(ctx, workspace)
				if err != nil {
					return err
				}
				admission, err := measureChildBatchAdmission(ctx, repo, parent, proposal, batch, maxQueued)
				if err != nil {
					return err
				}
				verdict := map[string]any{"allowed": true, "limits": limits, "limits_source": source}
				if err := delegate.ValidateChildBatch(parent, proposal, limits, admission); err != nil {
					verdict["allowed"] = false
					verdict["reason"] = err.Error()
				}
				inspection["admission"] = verdict
				return writeJSON(cmd, inspection)
			}
		},
	}
	cmd.Flags().StringVar(&workspaceFlag, "workspace", "", "project directory")
	cmd.Flags().StringVar(&approval, "approve", "", "approve and dispatch this exact batch ID")
	cmd.Flags().StringVar(&rejection, "reject", "", "reject this exact batch ID")
	cmd.Flags().StringVar(&resume, "resume", "", "return the completed batch results to the parent job")
	cmd.Flags().StringVar(&nativeResults, "native-results", "", "JSON results from the authorized native host")
	cmd.Flags().StringVar(&abandon, "abandon", "", "cancel and seal this exact batch, then resume the parent")
	cmd.Flags().StringVar(&status, "status", "", "show the ledger and per-unit dispatch of this batch without resuming anything")
	cmd.Flags().IntVar(&maxQueued, "max-queued", 0, "maximum queued jobs allowed (0 = unlimited); a batch that cannot fit is rejected whole")
	cmd.MarkFlagsMutuallyExclusive("approve", "reject", "resume", "abandon", "status")
	return cmd
}

// measureChildBatchAdmission gathers the tree, batch and queue facts the admission policy reads; it only queries.
func measureChildBatchAdmission(ctx context.Context, repo *projectsqlite.DelegateJobRepositorySQLite, parent *project.DelegateJob, proposal project.ChildDelegationProposal, batch string, maxQueued int) (delegate.ChildBatchAdmission, error) {
	depth, err := repo.Depth(ctx, parent.ID)
	if err != nil {
		return delegate.ChildBatchAdmission{}, err
	}
	tree, err := repo.Descendants(ctx, parent.ID)
	if err != nil {
		return delegate.ChildBatchAdmission{}, err
	}
	ancestors, err := repo.Ancestors(ctx, parent.ID)
	if err != nil {
		return delegate.ChildBatchAdmission{}, err
	}
	admission := delegate.ChildBatchAdmission{
		ParentDepth: depth,
		Descendants: delegate.DescendantUnits(tree),
		Truncated:   tree.Truncated,
		MaxQueued:   maxQueued,
	}
	for _, ancestor := range ancestors {
		if ancestor.JobID == parent.ID {
			admission.CyclicParent = true
		}
	}
	if _, err := repo.GetChildBatch(ctx, batch); err == nil {
		admission.Decided = true
	} else if !errors.Is(err, delegate_jobs.ErrChildBatchNotFound) {
		return delegate.ChildBatchAdmission{}, err
	}
	if admission.Queued, err = repo.CountQueued(ctx); err != nil {
		return delegate.ChildBatchAdmission{}, err
	}
	admission.Pending = len(proposal.Units)
	if proposal.Mode == "native" {
		if admission.Decided {
			admission.Pending = 0
		}
		return admission, nil
	}
	jobs, err := repo.ListGroup(ctx, batch)
	if err != nil && !errors.Is(err, delegate_jobs.ErrGroupNotFound) {
		return delegate.ChildBatchAdmission{}, err
	}
	dispatched := 0
	for _, job := range jobs {
		if strings.HasPrefix(job.IdempotencyKey, batch+"-") {
			dispatched++
		}
	}
	if dispatched > admission.Pending {
		dispatched = admission.Pending
	}
	admission.Pending -= dispatched
	return admission, nil
}

// inspectChildBatch reconciles the proposed units with the durable ledger and
// the Jobs already dispatched for the batch, so inspection shows per unit
// whether it is dispatched or missing and which mode the batch really has.
func inspectChildBatch(ctx context.Context, repo *projectsqlite.DelegateJobRepositorySQLite, batch string, proposal project.ChildDelegationProposal) (map[string]any, error) {
	mode := project.ChildBatchMode(proposal.Mode)
	sealed := false
	var outcome project.ChildBatchOutcome
	sealedUnits := make(map[string]bool)
	if ledger, err := repo.GetChildBatch(ctx, batch); err == nil {
		mode = ledger.Mode
		if ledger.Results != nil {
			sealed, outcome = true, ledger.Results.Outcome
			for _, unit := range ledger.Results.Units {
				sealedUnits[unit.Ticket] = true
			}
		}
	} else if !errors.Is(err, delegate_jobs.ErrChildBatchNotFound) {
		return nil, err
	}
	dispatched := make(map[string]bool)
	if jobs, err := repo.ListGroup(ctx, batch); err == nil {
		for _, job := range jobs {
			dispatched[job.TicketID] = true
		}
	} else if !errors.Is(err, delegate_jobs.ErrGroupNotFound) {
		return nil, err
	}
	units := make([]map[string]string, 0, len(proposal.Units))
	for _, unit := range proposal.Units {
		dispatch := delegate_jobs.DelegationUnitMissing
		if dispatched[unit.Ticket] || sealedUnits[unit.Ticket] {
			dispatch = delegate_jobs.DelegationUnitDispatched
		}
		units = append(units, map[string]string{"ticket": unit.Ticket, "role": unit.Role, "mode": string(mode), "dispatch": dispatch})
	}
	return map[string]any{"mode": mode, "sealed": sealed, "outcome": outcome, "units": units}, nil
}

// terminalChildState reports whether a dispatched child can no longer change
// state, matching the set sealedChildResults accepts.
func terminalChildState(state project.DelegateJobState) bool {
	switch state {
	case project.DelegateJobDone, project.DelegateJobFailed, project.DelegateJobExpired, project.DelegateJobSkipped, project.DelegateJobCancelled:
		return true
	}
	return false
}

// abandonChildBatch closes a decided batch that cannot complete. External
// children are cancelled through the JOB-09 group cancellation and the batch is
// sealed only when every child is terminal; native units are sealed host_owned
// because Pandorx cannot stop or confirm an agent the host owns. Repeating the
// command is safe: an existing matching seal is resumed, never rewritten.
func abandonChildBatch(ctx context.Context, cmd *cobra.Command, repo *projectsqlite.DelegateJobRepositorySQLite, runner *orchprocess.WorkerSpawnerExec, parent *project.DelegateJob, batch string) error {
	ledger, err := repo.GetChildBatch(ctx, batch)
	if err != nil {
		return fmt.Errorf("abandon batch %s: %w", batch, err)
	}
	if ledger.Results != nil {
		if outcome := ledger.Results.Outcome; outcome == project.ChildBatchOutcomeAbandoned || outcome == project.ChildBatchOutcomeHostOwned {
			return resumeAbandonedBatch(ctx, repo, runner, parent, batch, outcome)
		}
		return fmt.Errorf("batch %s is already sealed as %s; it cannot be abandoned", batch, ledger.Results.Outcome)
	}
	if ledger.Decision != "approve" {
		return fmt.Errorf("batch %s was %s, not approved; nothing to abandon", batch, ledger.Decision)
	}
	results := project.ChildBatchResults{
		Schema:  project.ChildBatchResultsSchema,
		Outcome: project.ChildBatchOutcomeAbandoned,
		Units:   []project.ChildBatchUnit{},
	}
	if ledger.Mode == project.ChildBatchModePandorx {
		if _, err := repo.Group(ctx, batch); err == nil {
			if _, err := repo.RequestGroupCancellation(ctx, batch, "child batch abandoned"); err != nil {
				return fmt.Errorf("cancel abandoned batch %s: %w", batch, err)
			}
		} else if !errors.Is(err, delegate_jobs.ErrGroupNotFound) {
			return err
		}
		jobs, err := repo.ListGroup(ctx, batch)
		if err != nil && !errors.Is(err, delegate_jobs.ErrGroupNotFound) {
			return err
		}
		var pending []string
		for _, job := range jobs {
			if !terminalChildState(project.DelegateJobState(job.State)) {
				pending = append(pending, job.ID+"="+job.State)
				continue
			}
			output := job.Output
			if job.Error != "" {
				output = job.Error
			}
			results.Units = append(results.Units, project.ChildBatchUnit{
				Ticket: job.TicketID, Role: job.Role, Mode: project.ChildBatchModePandorx,
				JobID: job.ID, LineageID: job.LineageID, State: job.State, Output: output,
			})
		}
		if len(pending) > 0 {
			_ = writeJSON(cmd, map[string]any{"batch_id": batch, "sealed": false, "pending": pending})
			return fmt.Errorf("batch %s still has %d non-terminal children (%s); close them (job cancel --force-indeterminate) and repeat --abandon", batch, len(pending), strings.Join(pending, ", "))
		}
	} else {
		// A native unit has no Job row and no state Pandorx can observe: the
		// seal says the host owns it instead of inventing a stop.
		results.Outcome = project.ChildBatchOutcomeHostOwned
	}
	if _, err := repo.SealChildBatch(ctx, batch, results); err != nil {
		return fmt.Errorf("seal abandoned batch %s: %w", batch, err)
	}
	return resumeAbandonedBatch(ctx, repo, runner, parent, batch, results.Outcome)
}

// resumeAbandonedBatch delivers an abandoned seal to the paused parent. It is
// the second half of the operation, so repeating it after an interruption
// between the seal and the resume finishes the recovery.
func resumeAbandonedBatch(ctx context.Context, repo *projectsqlite.DelegateJobRepositorySQLite, runner *orchprocess.WorkerSpawnerExec, parent *project.DelegateJob, batch string, outcome project.ChildBatchOutcome) error {
	answer := fmt.Sprintf("Child batch %s was abandoned (%s). Do not wait for it; report the blocker or propose a new batch.", batch, outcome)
	if outcome == project.ChildBatchOutcomeHostOwned {
		answer += " Its native units are host-owned: Pandorx cannot stop or confirm them."
	}
	if err := repo.ResumeChildCheckpoint(ctx, parent, answer); err != nil {
		return err
	}
	_, err := runner.EnsureRunner(ctx, 1)
	return err
}

// childBatchStatus reports one batch by id, independently of the parent's
// current proposal: the durable ledger and, per ticket, whether the unit is
// dispatched or still missing.
func childBatchStatus(ctx context.Context, repo *projectsqlite.DelegateJobRepositorySQLite, parentID, batch string) (map[string]any, error) {
	status := map[string]any{
		"batch_id": batch, "parent_job_id": parentID, "mode": project.ChildBatchModePandorx,
		"decision": "", "sealed": false, "units": []map[string]string{},
	}
	var sealed []project.ChildBatchUnit
	if ledger, err := repo.GetChildBatch(ctx, batch); err == nil {
		status["parent_job_id"], status["mode"], status["decision"] = ledger.ParentJobID, ledger.Mode, ledger.Decision
		if ledger.Results != nil {
			status["sealed"], status["outcome"] = true, ledger.Results.Outcome
			sealed = ledger.Results.Units
		}
	} else if !errors.Is(err, delegate_jobs.ErrChildBatchNotFound) {
		return nil, err
	}
	sealedTickets := make(map[string]bool, len(sealed))
	for _, unit := range sealed {
		sealedTickets[unit.Ticket] = true
	}
	jobs, err := repo.ListGroup(ctx, batch)
	if err != nil && !errors.Is(err, delegate_jobs.ErrGroupNotFound) {
		return nil, err
	}
	live := make(map[string]string, len(jobs))
	for _, job := range jobs {
		live[job.TicketID] = job.State
	}
	units := status["units"].([]map[string]string)
	for _, unit := range sealed {
		state := unit.State
		if current, ok := live[unit.Ticket]; ok {
			state = current
		}
		units = append(units, map[string]string{"ticket": unit.Ticket, "role": unit.Role, "mode": string(unit.Mode), "dispatch": delegate_jobs.DelegationUnitDispatched, "state": state})
	}
	for _, job := range jobs {
		if !sealedTickets[job.TicketID] {
			units = append(units, map[string]string{"ticket": job.TicketID, "role": job.Role, "mode": string(project.ChildBatchModePandorx), "dispatch": delegate_jobs.DelegationUnitDispatched, "state": job.State})
		}
	}
	status["units"] = units
	return status, nil
}

type childResult struct {
	Ticket  string `json:"ticket"`
	ID      string `json:"id"`
	Lineage string `json:"lineage_id,omitempty"`
	State   string `json:"state"`
	Output  string `json:"output,omitempty"`
}

func sealedChildResults(repo *projectsqlite.DelegateJobRepositorySQLite, cmd *cobra.Command, batch string, expected int) (project.ChildBatchResults, error) {
	jobs, err := repo.ListGroup(cmd.Context(), batch)
	if err != nil {
		return project.ChildBatchResults{}, err
	}
	if len(jobs) != expected {
		return project.ChildBatchResults{}, fmt.Errorf("batch %s has %d of %d expected jobs; retry approval to dispatch missing jobs", batch, len(jobs), expected)
	}
	results := project.ChildBatchResults{
		Schema:  project.ChildBatchResultsSchema,
		Outcome: project.ChildBatchOutcomeCompleted,
		Units:   make([]project.ChildBatchUnit, 0, len(jobs)),
	}
	for _, job := range jobs {
		switch project.DelegateJobState(job.State) {
		case project.DelegateJobDone, project.DelegateJobFailed, project.DelegateJobExpired, project.DelegateJobSkipped, project.DelegateJobCancelled:
			output := job.Output
			if job.Error != "" {
				output = job.Error
			}
			results.Units = append(results.Units, project.ChildBatchUnit{
				Ticket: job.TicketID, Role: job.Role, Mode: project.ChildBatchModePandorx,
				JobID: job.ID, LineageID: job.LineageID, State: job.State, Output: output,
			})
		default:
			return project.ChildBatchResults{}, fmt.Errorf("child job %s is %s; finish or review it before resuming the parent", job.ID, job.State)
		}
	}
	return results, nil
}

func readNativeChildResults(path string, proposal project.ChildDelegationProposal) (project.ChildBatchResults, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return project.ChildBatchResults{}, fmt.Errorf("read --native-results: %w", err)
	}
	var results []childResult
	if err := json.Unmarshal(raw, &results); err != nil {
		return project.ChildBatchResults{}, err
	}
	if len(results) != len(proposal.Units) {
		return project.ChildBatchResults{}, fmt.Errorf("expected one native result per approved unit")
	}
	units := make(map[string]project.ChildDelegationUnit, len(proposal.Units))
	for _, unit := range proposal.Units {
		units[unit.Ticket] = unit
	}
	sealed := project.ChildBatchResults{
		Schema:  project.ChildBatchResultsSchema,
		Outcome: project.ChildBatchOutcomeCompleted,
		Units:   make([]project.ChildBatchUnit, 0, len(results)),
	}
	for _, result := range results {
		unit, proposed := units[result.Ticket]
		if !proposed || result.ID == "" || (result.State != "done" && result.State != "failed" && result.State != "skipped" && result.State != "cancelled") {
			return project.ChildBatchResults{}, fmt.Errorf("invalid native result for ticket %q", result.Ticket)
		}
		delete(units, result.Ticket)
		sealed.Units = append(sealed.Units, project.ChildBatchUnit{
			Ticket: result.Ticket, Role: unit.Role, Mode: project.ChildBatchModeNative,
			AgentID: result.ID, LineageID: result.Lineage, State: result.State, Output: result.Output,
		})
	}
	return sealed, nil
}
