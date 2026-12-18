package delegate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	governance "github.com/yan2005dris-afk/pandorx/internal/governance/domain"
	"github.com/yan2005dris-afk/pandorx/internal/orchestration/app/run_flow"
	orchdomain "github.com/yan2005dris-afk/pandorx/internal/orchestration/domain"
	pdddomain "github.com/yan2005dris-afk/pandorx/internal/pdd/domain"
	"github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs"
	project "github.com/yan2005dris-afk/pandorx/internal/project/domain"
)

var (
	ErrRunNotApproved      = errors.New("delegate: the frozen task revision is not approved")
	ErrRunApprovalRevision = errors.New("delegate: the approval is for another task revision")
	ErrRunNotAuthorized    = errors.New("delegate: the run is not authorized")
	ErrRunDelegatedRole    = errors.New("delegate: a delegated role cannot authorize a run")
)

// ApprovalRevisionError reports an applied approval whose task revision does
// not match the frozen one: the task changed after it was approved.
type ApprovalRevisionError struct {
	TaskSlug        string
	Frozen, Applied int64
}

func (e *ApprovalRevisionError) Error() string {
	return fmt.Sprintf("delegate: task %q is frozen at revision %d but its applied approval is for revision %d; authorize the current revision explicitly",
		e.TaskSlug, e.Frozen, e.Applied)
}

func (e *ApprovalRevisionError) Unwrap() error { return ErrRunApprovalRevision }

// DelegationDecisionReader names the scope, source and reason of a decision (A40.2).
type DelegationDecisionReader interface {
	Decision() (governance.DelegationDecision, error)
}

// ApprovalLister lists the approvals of one task in a state; the SQLite ledger implements it.
type ApprovalLister interface {
	List(ctx context.Context, taskSlug string, state pdddomain.ApprovalState) ([]pdddomain.Approval, error)
}

// RunAuthorization is the resolved dispatch that consumes an approved
// revision: the frozen task and configuration and the Job that executes it.
type RunAuthorization struct {
	Frozen          pdddomain.FrozenTask
	Config          orchdomain.FrozenConfig
	Job             *project.DelegateJob
	IdempotencyKey  string
	AcceptTaskDrift bool
}

// AuthorizeRun records the authorization of one execution and dispatches its
// Job at most once (ADR 0040 D3/D4). It runs the shared A40.2 guard, requires
// the delegation policy, binds an applied approval (or the registered legacy
// window) to the frozen revision, keys the run by that identity and its Job by
// the run, and moves the run to dispatched by CAS. A replay returns the stored
// run and Job without enqueueing another.
func AuthorizeRun(ctx context.Context, cfg Config, auth RunAuthorization) (project.ExecutionRun, *project.DelegateJob, error) {
	if err := run_flow.RequireParentOrchestrator("delegate"); err != nil {
		return project.ExecutionRun{}, nil, fmt.Errorf("%w: %v", ErrRunDelegatedRole, err)
	}
	switch {
	case cfg.Runs == nil:
		return project.ExecutionRun{}, nil, missingPort("delegate: the server has no execution run store")
	case cfg.Jobs == nil:
		return project.ExecutionRun{}, nil, missingPort("delegate: the server has no job store for the run")
	case auth.Job == nil:
		return project.ExecutionRun{}, nil, errors.New("delegate: the run authorization needs the job it dispatches")
	case strings.TrimSpace(auth.Frozen.Slug) == "" || strings.TrimSpace(auth.Frozen.PlanHash) == "":
		return project.ExecutionRun{}, nil, errors.New("delegate: the run authorization needs a frozen task with a slug and a plan hash")
	}
	if auth.Job.Role != auth.Config.Role || auth.Job.Provider != auth.Config.Provider || auth.Job.Model != auth.Config.Model {
		return project.ExecutionRun{}, nil, fmt.Errorf("delegate: the job %s/%s/%s is not the frozen %s/%s/%s",
			auth.Job.Role, auth.Job.Provider, auth.Job.Model, auth.Config.Role, auth.Config.Provider, auth.Config.Model)
	}
	if approvalRequired := auth.Job.RequireReviewApproval == nil || *auth.Job.RequireReviewApproval; approvalRequired != auth.Config.RequireReviewApproval {
		return project.ExecutionRun{}, nil, fmt.Errorf("delegate: the job review approval %t is not the frozen %t", approvalRequired, auth.Config.RequireReviewApproval)
	}
	decision, err := runDelegationDecision(ctx, cfg)
	if err != nil {
		return project.ExecutionRun{}, nil, err
	}
	authorization, err := resolveRunAuthorization(ctx, cfg, auth.Frozen)
	if err != nil {
		return project.ExecutionRun{}, nil, err
	}
	authorization.Scope, authorization.Source = string(decision.Scope), decision.Source
	if strings.TrimSpace(decision.Reason) != "" {
		authorization.Reason = decision.Reason
	}

	run, found, err := findRunForAuthorization(ctx, cfg, auth, authorization)
	if err != nil {
		return project.ExecutionRun{}, nil, err
	}
	if !found {
		key := strings.TrimSpace(auth.IdempotencyKey)
		if key == "" {
			approval := authorization.ApprovalID
			if approval == "" {
				approval = "legacy"
			}
			key = fmt.Sprintf("run:%s:%d:%s:%s", auth.Frozen.Slug, auth.Frozen.Revision, approval, auth.Config.Role)
		}
		candidate := project.ExecutionRun{
			Task: runFrozenTask(auth.Frozen), Authorization: authorization,
			IdempotencyKey: key, State: project.RunStateAuthorized,
		}
		stored, _, err := cfg.Runs.Create(ctx, &candidate)
		if err != nil {
			return project.ExecutionRun{}, nil, err
		}
		run = stored
	}
	if run.State != project.RunStateAuthorized {
		job, err := cfg.Jobs.Get(ctx, run.References.JobID)
		if err != nil {
			return project.ExecutionRun{}, nil, fmt.Errorf("delegate: read the job of %s: %w", run.ID, err)
		}
		return run, job, nil
	}
	auth.Job.IdempotencyKey = "run:" + run.ID
	if err := cfg.Jobs.Enqueue(ctx, auth.Job); err != nil {
		return project.ExecutionRun{}, nil, fmt.Errorf("delegate: enqueue the job of %s: %w", run.ID, err)
	}
	attached, err := cfg.Runs.AttachJob(ctx, run.ID, auth.Job.ID, run.Generation)
	if err != nil {
		return project.ExecutionRun{}, nil, err
	}
	return attached, auth.Job, nil
}

// runDelegationDecision reads the effective policy decision and refuses a denial (A40.2).
func runDelegationDecision(ctx context.Context, cfg Config) (governance.DelegationDecision, error) {
	if cfg.Authorization == nil {
		return governance.DelegationDecision{}, ErrRunNotAuthorized
	}
	decision := governance.DelegationDecision{Allowed: true, Source: "delegation policy"}
	if reader, ok := cfg.Authorization.(DelegationDecisionReader); ok {
		read, err := reader.Decision()
		if err != nil {
			return governance.DelegationDecision{}, fmt.Errorf("delegate: read the authorization: %w", err)
		}
		decision = read
	} else if allowed, err := cfg.Authorization.DelegationAllowed(ctx); err != nil {
		return governance.DelegationDecision{}, fmt.Errorf("delegate: read the authorization: %w", err)
	} else if !allowed {
		return governance.DelegationDecision{}, ErrRunNotAuthorized
	}
	if !decision.Allowed {
		return decision, fmt.Errorf("%w: %s", ErrRunNotAuthorized, strings.TrimSpace(decision.Reason))
	}
	return decision, nil
}

// resolveRunAuthorization names the durable evidence that approved the frozen
// revision: an applied approval at it, or the legacy window of a progress task.
func resolveRunAuthorization(ctx context.Context, cfg Config, frozen pdddomain.FrozenTask) (project.Authorization, error) {
	var applied []pdddomain.Approval
	if cfg.Approvals != nil {
		lister, ok := cfg.Approvals.(ApprovalLister)
		if !ok {
			return project.Authorization{}, missingPort("delegate: the approval ledger cannot list the approvals of a task")
		}
		list, err := lister.List(ctx, frozen.Slug, pdddomain.ApprovalApplied)
		if err != nil {
			return project.Authorization{}, fmt.Errorf("delegate: list the approvals of %q: %w", frozen.Slug, err)
		}
		applied = list
	}
	for _, approval := range applied {
		if approval.Decision == pdddomain.DecisionApprove && approval.TaskRevision == frozen.Revision {
			return project.Authorization{Basis: project.AuthorizationBasisApproval, ApprovalID: approval.ID}, nil
		}
	}
	if len(applied) > 0 {
		return project.Authorization{}, &ApprovalRevisionError{TaskSlug: frozen.Slug, Frozen: frozen.Revision, Applied: applied[0].TaskRevision}
	}
	if frozen.Status == pdddomain.ColumnProgress {
		return project.Authorization{
			Basis:  project.AuthorizationBasisLegacyTaskStatus,
			Reason: "task is in progress without refinement approval history",
		}, nil
	}
	return project.Authorization{}, fmt.Errorf("%w: task %q is %q at revision %d; approve it before running",
		ErrRunNotApproved, frozen.Slug, frozen.Status, frozen.Revision)
}

// findRunForAuthorization returns the run a request already owns and refuses
// a drifted task.
func findRunForAuthorization(ctx context.Context, cfg Config, auth RunAuthorization, authorization project.Authorization) (project.ExecutionRun, bool, error) {
	var (
		run project.ExecutionRun
		err error
	)
	switch {
	case authorization.ApprovalID != "":
		run, err = cfg.Runs.GetByApproval(ctx, authorization.ApprovalID)
		if errors.Is(err, delegate_jobs.ErrRunNotFound) {
			return project.ExecutionRun{}, false, nil
		}
		if err != nil {
			return project.ExecutionRun{}, false, err
		}
	default:
		return project.ExecutionRun{}, false, nil
	}
	if err := runTaskDrift(run, auth.Frozen); err != nil && !auth.AcceptTaskDrift {
		return project.ExecutionRun{}, false, err
	}
	return run, true, nil
}

func runFrozenTask(task pdddomain.FrozenTask) project.FrozenTask {
	return project.FrozenTask{
		Slug: task.Slug, Representation: project.TaskRepresentation(task.Representation),
		Revision: task.Revision, Status: task.Status, PlanHash: task.PlanHash,
	}
}

func runTaskDrift(run project.ExecutionRun, current pdddomain.FrozenTask) error {
	return pdddomain.FrozenTask{
		Slug: run.Task.Slug, Representation: pdddomain.Representation(run.Task.Representation),
		Revision: run.Task.Revision, Status: run.Task.Status, PlanHash: run.Task.PlanHash,
	}.Drift(current)
}

// ExecutionRunIDForJob returns the run named by a claimed Job, or "" when the
// Job predates runs. The Job key names the run; the run row must exist and must
// not be bound to another Job. An authorized run still unbound is returned so
// reconciliation can bind it after a crash between enqueue and the CAS.
func ExecutionRunIDForJob(ctx context.Context, runs delegate_jobs.RunRepository, job *project.DelegateJob) string {
	if runs == nil || job == nil || !strings.HasPrefix(job.IdempotencyKey, "run:") {
		return ""
	}
	run, err := runs.Get(ctx, strings.TrimPrefix(job.IdempotencyKey, "run:"))
	if err != nil || (run.References.JobID != "" && run.References.JobID != job.ID) {
		return ""
	}
	return run.ID
}
